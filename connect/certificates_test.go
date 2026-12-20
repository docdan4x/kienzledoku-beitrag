package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func testLeaf(t *testing.T, name string, from, until time.Time) tls.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := x509.Certificate{SerialNumber: big.NewInt(9), Subject: pkix.Name{CommonName: name}, NotBefore: from, NotAfter: until, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, DNSNames: []string{name}}
	if name == "127.0.0.1" {
		cert.IPAddresses = []net.IP{net.ParseIP(name)}
	}
	der, err := x509.CreateCertificate(rand.Reader, &cert, &cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key, Leaf: leaf}
}
func newLeaf(t *testing.T) tls.Certificate {
	now := time.Now()
	return testLeaf(t, "praxis.invalid", now.Add(-time.Hour), now.Add(time.Hour))
}
func testPin(cert tls.Certificate) certificatePin {
	return certificatePin{digest(cert.Leaf), base64.StdEncoding.EncodeToString(cert.Leaf.Raw), time.Now().UTC()}
}

type fixture struct {
	*httptest.Server
	leaf  atomic.Pointer[tls.Certificate]
	calls atomic.Int32
}

func newFixture(t *testing.T, leaf tls.Certificate, handler http.HandlerFunc) *fixture {
	t.Helper()
	f := &fixture{}
	f.leaf.Store(&leaf)
	f.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.calls.Add(1)
		if handler != nil {
			handler(w, r)
			return
		}
		w.WriteHeader(200)
	}))
	f.Config.ErrorLog = log.New(io.Discard, "", 0)
	f.TLS = &tls.Config{GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return f.leaf.Load(), nil }}
	// httptest installs a default certificate when the list is empty. Force
	// selection through GetConfigForClient even for IP connections without SNI.
	f.TLS.GetConfigForClient = func(*tls.ClientHelloInfo) (*tls.Config, error) {
		return &tls.Config{Certificates: []tls.Certificate{*f.leaf.Load()}}, nil
	}
	f.StartTLS()
	t.Cleanup(f.Close)
	return f
}
func (s *fixture) port() int { return s.Listener.Addr().(*net.TCPAddr).Port }
func testSettings(t *testing.T, c config) (settingsHandler, snapshot) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	s, err := saveConfig(path, "", c)
	if err != nil {
		t.Fatal(err)
	}
	return newSettingsHandler(path, "127.0.0.1:12345", "test", make(chan struct{}, 1)), s
}
func reviewed(t *testing.T, h settingsHandler, s snapshot, id string) (settingsAction, []certificateReport) {
	t.Helper()
	a := settingsAction{Config: s.Config, Module: id, Revision: s.Revision}
	// Settings JSON never carries pins or internal report fields.
	a.Config.pins = nil
	rr, err := h.preview(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rr {
		if r.Error != "" {
			t.Fatal(r.Error)
		}
		a.Approvals = append(a.Approvals, approval{r.Module, r.Review})
	}
	return a, rr
}
func TestCertificatePairChangeAndRevocation(t *testing.T) {
	leaf := newLeaf(t)
	other := newLeaf(t)
	f := newFixture(t, leaf, nil)
	cdn := newFixture(t, leaf, nil)
	c := synthetic()
	c.T2med.Target = f.URL + "/aps/fhir/api/r4"
	c.T2med.CDNPort = cdn.port()
	h, s := testSettings(t, c)
	a, rr := reviewed(t, h, s, "t2med")
	if len(rr) != 2 || rr[0].Regular || rr[0].Allowed || !rr[0].CanPin || rr[0].Subject == "" || rr[0].Issuer == "" || rr[0].SHA256 != rr[1].SHA256 || rr[0].NotAfter.IsZero() {
		t.Fatalf("invalid review %#v", rr[0].certificateInfo)
	}
	if f.calls.Load() != 0 || cdn.calls.Load() != 0 {
		t.Fatal("diagnostics sent HTTP")
	}
	if _, err := testModule("t2med", s.Config); err == nil {
		t.Fatal("auto-pinned")
	}
	cdn.leaf.Store(&other)
	if _, err := h.approve(context.Background(), a); err == nil {
		t.Fatal("changed between review and save")
	}
	if s0, _ := readSnapshot(h.path); s0.Revision != s.Revision {
		t.Fatal("partial write")
	}
	a, _ = reviewed(t, h, s, "t2med")
	if _, err := h.approve(context.Background(), a); err == nil {
		t.Fatal("wrong certificate pair")
	}
	cdn.leaf.Store(&leaf)
	a, _ = reviewed(t, h, s, "t2med")
	saved, err := h.approve(context.Background(), a)
	if err != nil || len(saved.Certificates) != 2 {
		t.Fatal(err)
	}
	if _, err := h.approve(context.Background(), a); err == nil {
		t.Fatal("replayed approval")
	}
	for _, id := range []string{"t2med", "cdn"} {
		if _, err := testModule(id, saved.Config); err != nil {
			t.Fatal(id, err)
		}
	}
	// Reload and save like a browser form with no pin fields.
	input := saved.Config
	input.pins = nil
	saved, err = saveConfig(h.path, saved.Revision, input)
	if err != nil || len(saved.Certificates) != 2 {
		t.Fatal("form lost pins", err)
	}
	f.leaf.Store(&other)
	a, rr = reviewed(t, h, saved, "t2med")
	if rr[0].Previous != digest(leaf.Leaf) || rr[0].SHA256 != digest(other.Leaf) || rr[0].Allowed || !rr[1].Allowed {
		t.Fatal("change not detected independently")
	}
	a.Approvals = a.Approvals[:1]
	replaced, err := h.approve(context.Background(), a)
	if err != nil || len(replaced.Certificates) != 2 {
		t.Fatal(err)
	}
	removed, err := h.revoke(settingsAction{Revision: replaced.Revision, Address: rr[0].Address, SHA256: rr[0].SHA256})
	if err != nil || len(removed.Certificates) != 1 {
		t.Fatal(err)
	}
	if _, err := testModule("t2med", removed.Config); err == nil {
		t.Fatal("revocation ignored")
	}
	if _, err := testModule("cdn", removed.Config); err != nil {
		t.Fatal("wrong port revoked")
	}
}
func TestPinDatesAndNoLegacyBypass(t *testing.T) {
	now := time.Now()
	for _, delta := range []time.Duration{-time.Hour * 2, time.Hour * 2} {
		leaf := testLeaf(t, "praxis.invalid", now.Add(delta), now.Add(delta+time.Hour))
		server := newFixture(t, leaf, nil)
		c := synthetic()
		c.T2med.Target = server.URL + "/aps/fhir/api/r4"
		c.T2med.AllowInsecureTLS = true
		ep, _ := c.endpoint("t2med")
		c.pins = map[string]certificatePin{ep.address: testPin(leaf)}
		r := inspectCertificate(context.Background(), "t2med", c)
		if r.Allowed || r.CanPin || r.Regular || r.SHA256 == "" {
			t.Fatal("invalid validity accepted")
		}
		cfg, err := ep.clientTLS(c.pins)
		if err != nil {
			t.Fatal(err)
		}
		if conn, err := tls.Dial("tcp", ep.address, cfg); err == nil {
			conn.Close()
			t.Fatal("expired or premature pinned TLS accepted")
		}
		cfg, _ = ep.clientTLS(nil)
		if cfg.InsecureSkipVerify {
			t.Fatal("unconditional TLS bypass")
		}
	}
}

func TestPinMandatoryEvenWithTrustedReplacement(t *testing.T) {
	now := time.Now()
	old, current := newLeaf(t), testLeaf(t, "127.0.0.1", now.Add(-time.Hour), now.Add(time.Hour))
	server := newFixture(t, current, nil)
	ca := filepath.Join(t.TempDir(), "ca.pem")
	if err := os.WriteFile(ca, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: current.Leaf.Raw}), 0600); err != nil {
		t.Fatal(err)
	}
	c := synthetic()
	c.T2med.Target = server.URL + "/aps/fhir/api/r4"
	c.T2med.CAFile = ca
	ep, _ := c.endpoint("t2med")
	c.pins = map[string]certificatePin{ep.address: testPin(old)}
	r := inspectCertificate(context.Background(), "t2med", c)
	if !r.Regular || r.Allowed || !r.CanPin {
		t.Fatalf("trusted replacement should still be blocked: %s", r.Result)
	}
	cfg, _ := ep.clientTLS(c.pins)
	if conn, err := tls.Dial("tcp", ep.address, cfg); err == nil {
		conn.Close()
		t.Fatal("trusted replacement bypassed pin")
	}
	cfg, _ = ep.clientTLS(nil)
	conn, err := tls.Dial("tcp", ep.address, cfg)
	if err != nil {
		t.Fatal(err)
	}
	conn.Close()
}

func TestRunningServiceUsesCurrentPins(t *testing.T) {
	cert := newLeaf(t)
	fhir := newFixture(t, cert, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") == "" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("wrong FHIR credentials")
		}
	})
	cdn := newFixture(t, cert, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-API-Key") != "" || r.Header.Get("Authorization") != "Bearer synthetic" {
			t.Error("wrong CDN headers")
		}
	})
	c := synthetic()
	c.T2med.Target = fhir.URL + "/aps/fhir/api/r4"
	c.T2med.CDNPort = cdn.port()
	c.Modules["ocr"] = moduleConfig{Enabled: true, Mode: "server", URL: "https://desk.invalid", Service: &serviceRole{Enabled: true}}
	h, s := testSettings(t, c)
	a, rr := reviewed(t, h, s, "t2med")
	saved, err := h.approve(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	input, write := io.Pipe()
	read, output := io.Pipe()
	done := make(chan error, 1)
	go func() { err := serveAt(h.path, ocrProxy, input, output); output.Close(); done <- err }()
	defer write.Close()
	fmt.Fprintln(write, "{}")
	var answer struct{ URL, Token string }
	if err := json.NewDecoder(read).Decode(&answer); err != nil {
		t.Fatal(err)
	}
	query := func(path string, want int) {
		req, _ := http.NewRequest("GET", answer.URL+path, nil)
		req.Header.Set(capabilityHeader, answer.Token)
		req.Header.Set("Authorization", "Bearer synthetic")
		client := http.Client{Timeout: 5 * time.Second}
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != want {
			t.Fatalf("%s got %d expected %d", path, res.StatusCode, want)
		}
	}
	query("/Patient", 200)
	query("/_ocr_cdn/cdn/test", 200)
	if err = run(h.path, []string{"--disable", "ocr", "service"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	query("/Patient", 502)
	if err = run(h.path, []string{"--enable", "ocr", "service"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err = run(h.path, []string{"--disable", "ocr", "workstation"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	saved, err = readSnapshot(h.path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = h.revoke(settingsAction{Revision: saved.Revision, Address: rr[1].Address, SHA256: rr[1].SHA256}); err != nil {
		t.Fatal(err)
	}
	query("/_ocr_cdn/cdn/test", 502)
	query("/Patient", 200)
	changed := newLeaf(t)
	fhir.leaf.Store(&changed)
	query("/Patient", 502)
	if fhir.calls.Load() != 2 || cdn.calls.Load() != 1 {
		t.Fatal("HTTP sent despite mismatch")
	}
	write.Close()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestProtectedApprovalAPI(t *testing.T) {
	server := newFixture(t, newLeaf(t), nil)
	c := synthetic()
	c.Modules["sumup"] = moduleConfig{Mode: "server", Enabled: true, URL: server.URL}
	h, s := testSettings(t, c)
	call := func(route string, body any, token string, want int) []byte {
		data, _ := json.Marshal(body)
		req := httptest.NewRequest("POST", "/api/"+route, bytes.NewReader(data))
		req.Host = h.host
		req.Header.Set("Origin", "http://"+h.host)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Connect-Session", token)
		reply := httptest.NewRecorder()
		h.ServeHTTP(reply, req)
		if reply.Code != want {
			t.Fatalf("%s status %d wanted %d: %s", route, reply.Code, want, reply.Body.String())
		}
		return reply.Body.Bytes()
	}
	a := settingsAction{Module: "sumup", Config: c, Revision: s.Revision}
	call("pin", a, h.token, 422)
	var response struct{ Certificates []certificateReport }
	if err := json.Unmarshal(call("test", a, h.token, 200), &response); err != nil || len(response.Certificates) != 1 {
		t.Fatal("missing review")
	}
	a.Approvals = []approval{{"sumup", response.Certificates[0].Review}}
	call("pin", a, "", 403)
	call("pin", a, h.token, 200)
	call("pin", a, h.token, 422)
	call("config", map[string]any{"config": c, "certificates": map[string]string{"fake": "fake"}}, h.token, 400)
	if server.calls.Load() != 0 {
		t.Fatal("certification must be TLS only")
	}
}

func TestLabCertificateDiagnostics(t *testing.T) {
	host := os.Getenv("KD_TLS_TEST_HOST")
	if host == "" {
		t.Skip("only for an explicitly specified TLS test installation")
	}
	c := synthetic()
	c.T2med.Target = "https://" + net.JoinHostPort(host, "16567") + "/aps/fhir/api/r4"
	c.Modules["ocr"] = moduleConfig{Enabled: true, Mode: "server", URL: "https://" + net.JoinHostPort(host, "8444")}
	reports := append(inspect(context.Background(), "t2med", c), inspectCertificate(context.Background(), "ocr", c))
	for _, r := range reports {
		t.Log(r.Module, "regular", r.Regular, "eligible", r.CanPin, "reason", r.Result)
		if r.Error != "" || r.SHA256 == "" {
			t.Fatal(r.Error)
		}
	}
	if !reports[0].CanPin || !reports[1].CanPin {
		t.Fatal("expected pinnable T2med leaf")
	}
	if reports[0].SHA256 != reports[1].SHA256 {
		t.Fatal("different certificates")
	}
}

func TestRecord192LegacyFlagCannotRelaxTLS(t *testing.T) {
	cert := newLeaf(t)
	origin := newFixture(t, cert, nil)
	c := synthetic()
	c.T2med.Target = origin.URL + "/aps/fhir/api/r4"
	h, _ := testSettings(t, c)
	raw, err := os.ReadFile(h.path)
	if err != nil {
		t.Fatal(err)
	}
	// Read an existing 2.0.1 file *and* the existing 1.9.2 start request.
	old := bytes.Replace(raw, []byte("[t2med]"), []byte("[t2med]\nallow_insecure_tls = true"), 1)
	if err = os.WriteFile(h.path, old, 0600); err != nil {
		t.Fatal(err)
	}
	current, err := loadConfig(h.path)
	if err != nil {
		t.Fatal(err)
	}
	legacy := proxyConfig{Target: c.T2med.Target, AllowInsecureTLS: true}
	if e := current.checkProxy("record", legacy); e != nil {
		t.Fatal(e)
	}
	tr, e := sessionTransport(h.path, "record", current, legacy)
	if e != nil {
		t.Fatal(e)
	}
	defer tr.CloseIdleConnections()
	client := http.Client{Transport: tr, Timeout: 5 * time.Second}
	if res, e := client.Get(c.T2med.Target); e == nil {
		res.Body.Close()
		t.Fatal("old insecure setting bypassed verification")
	}
	if origin.calls.Load() != 0 {
		t.Fatal("request sent before approval")
	}
}
