package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"net"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

var (
	errPinMismatch = errors.New("Serverzertifikat geändert. Freigabe in Connect prüfen.")
	errPinInvalid  = errors.New("Serverzertifikat abgelaufen, noch nicht gültig oder für TLS ungeeignet.")
	errEndpoint    = errors.New("Die HTTPS-Adresse ist nicht für diese Verbindung eingerichtet.")
)

// A pin covers one TLS endpoint, never all ports of a machine. Persist the
// public leaf so even offline administrators can inspect the old certificate.
type certificatePin struct {
	SHA256     string    `toml:"sha256"`
	DER        string    `toml:"der"`
	ApprovedAt time.Time `toml:"approved_at"`
}

type certificateInfo struct {
	Address    string     `json:"address"`
	Subject    string     `json:"subject"`
	Issuer     string     `json:"issuer"`
	NotBefore  time.Time  `json:"not_before"`
	NotAfter   time.Time  `json:"not_after"`
	SHA256     string     `json:"sha256"`
	ApprovedAt *time.Time `json:"approved_at,omitempty"`
}

type endpoint struct {
	host, address, ca string
}

func makeEndpoint(host, port, ca string) (endpoint, error) {
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 || host == "" || invalidText(host) {
		return endpoint{}, errEndpoint
	}
	host = strings.ToLower(host)
	return endpoint{host, net.JoinHostPort(host, strconv.Itoa(n)), ca}, nil
}

func (c config) endpoint(id string) (endpoint, error) {
	if id == "t2med" || id == "cdn" {
		u, err := targetURL(c.T2med.Target)
		if err != nil {
			return endpoint{}, errEndpoint
		}
		port := portOrDefault(u)
		if id == "cdn" {
			port = strconv.Itoa(c.T2med.CDNPort)
		}
		return makeEndpoint(u.Hostname(), port, c.T2med.CAFile)
	}
	m, ok := c.Modules[id]
	if !ok || m.Mode != "server" || !validOrigin(m.URL) {
		return endpoint{}, errEndpoint
	}
	u, _ := url.Parse(m.URL)
	return makeEndpoint(u.Hostname(), portOrDefault(u), m.CAFile)
}

func digest(leaf *x509.Certificate) string {
	sum := sha256.Sum256(leaf.Raw)
	return hex.EncodeToString(sum[:])
}

func infoFor(address string, leaf *x509.Certificate) certificateInfo {
	subject := leaf.Subject.String()
	if subject == "" {
		names := append([]string{}, leaf.DNSNames...)
		for _, ip := range leaf.IPAddresses {
			names = append(names, ip.String())
		}
		subject = strings.Join(names, ", ")
	}
	return certificateInfo{Address: address, Subject: subject, Issuer: leaf.Issuer.String(), NotBefore: leaf.NotBefore, NotAfter: leaf.NotAfter, SHA256: digest(leaf)}
}

func storedCertificates(pins map[string]certificatePin) ([]certificateInfo, error) {
	list := make([]certificateInfo, 0, len(pins))
	for addr, pin := range pins {
		host, port, e := net.SplitHostPort(addr)
		ep, err := makeEndpoint(host, port, "")
		raw, decodeErr := base64.StdEncoding.DecodeString(pin.DER)
		leaf, parseErr := x509.ParseCertificate(raw)
		if e != nil || err != nil || ep.address != addr || decodeErr != nil || parseErr != nil || digest(leaf) != pin.SHA256 {
			return nil, errors.New("Ungültige Zertifikatsbindung in der Systemdatei. Zugriff gesperrt.")
		}
		info := infoFor(addr, leaf)
		at := pin.ApprovedAt
		info.ApprovedAt = &at
		list = append(list, info)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Address < list[j].Address })
	return list, nil
}

func rootsFor(path string) (*x509.CertPool, error) {
	if path == "" {
		return nil, nil
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		roots = x509.NewCertPool()
	}
	data, err := os.ReadFile(path)
	if err != nil || !roots.AppendCertsFromPEM(data) {
		return nil, errors.New("CA-Zertifikat kann nicht geladen werden.")
	}
	return roots, nil
}

// Trust the exact presented leaf instead of its issuer and DNS name only.
// Enforce dates, critical extensions and TLS server key usage even on a pin.
func eligibleLeaf(cert *x509.Certificate, now time.Time) error {
	if now.Before(cert.NotBefore) || !now.Before(cert.NotAfter) {
		return errPinInvalid
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	if _, err := cert.Verify(x509.VerifyOptions{Roots: roots, CurrentTime: now, KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}); err != nil {
		return errPinInvalid
	}
	return nil
}

func verifyPinned(state tls.ConnectionState, fp string) error {
	if len(state.PeerCertificates) == 0 || fp == "" {
		return errPinInvalid
	}
	leaf := state.PeerCertificates[0]
	if digest(leaf) != fp {
		return errPinMismatch
	}
	return eligibleLeaf(leaf, time.Now())
}

func (e endpoint) clientTLS(pins map[string]certificatePin) (*tls.Config, error) {
	roots, err := rootsFor(e.ca)
	if err != nil {
		return nil, err
	}
	cfg := &tls.Config{ServerName: e.host, MinVersion: tls.VersionTLS12, RootCAs: roots}
	if pin, ok := pins[e.address]; ok {
		// Go's default DNS/PKI path cannot accept a mismatched self-signed
		// certificate. VerifyConnection enforces this endpoint's exact leaf instead.
		cfg.VerifyConnection = func(state tls.ConnectionState) error { return verifyPinned(state, pin.SHA256) }
		cfg.InsecureSkipVerify = true
	}
	return cfg, nil
}

// One fresh handshake per upstream request. A running service picks up
// revocations and replacements without reusing a stale TLS connection.
func sessionTransport(path, id string, c config, request proxyConfig) (*http.Transport, error) {
	if _, err := rootsFor(c.T2med.CAFile); err != nil {
		return nil, err
	}
	dial := func(ctx context.Context, network, addr string) (net.Conn, error) {
		current, err := loadConfig(path)
		if err != nil {
			return nil, err
		}
		if err = current.checkProxy(id, request); err != nil {
			return nil, err
		}
		host, port, err := net.SplitHostPort(addr)
		if err != nil {
			return nil, errEndpoint
		}
		dest, err := makeEndpoint(host, port, "")
		if err != nil {
			return nil, err
		}
		ep, err := current.endpoint("t2med")
		if err != nil {
			return nil, err
		}
		if dest.address != ep.address {
			if current.T2med.CDNPort != c.T2med.CDNPort {
				return nil, errEndpoint
			}
			ep, err = current.endpoint("cdn")
			if err != nil || dest.address != ep.address {
				return nil, errEndpoint
			}
		}
		cfg, err := ep.clientTLS(current.pins)
		if err != nil {
			return nil, err
		}
		d := tls.Dialer{Config: cfg, NetDialer: &net.Dialer{Timeout: 10 * time.Second}}
		return d.DialContext(ctx, network, ep.address)
	}
	return &http.Transport{DialTLSContext: dial, DisableKeepAlives: true, DisableCompression: true, ResponseHeaderTimeout: 30 * time.Second}, nil
}

type certificateReport struct {
	certificateInfo
	Module   string `json:"module"`
	Regular  bool   `json:"regular"`
	Result   string `json:"result"`
	Allowed  bool   `json:"allowed"`
	CanPin   bool   `json:"can_pin"`
	Previous string `json:"previous,omitempty"`
	Error    string `json:"error,omitempty"`
	Review   string `json:"review,omitempty"`
	raw      []byte
}

func regularVerification(certs []*x509.Certificate, ep endpoint, roots *x509.CertPool) (bool, string, bool) {
	leaf := certs[0]
	if err := eligibleLeaf(leaf, time.Now()); err != nil {
		return false, err.Error(), false
	}
	chain := x509.NewCertPool()
	for _, cert := range certs[1:] {
		chain.AddCert(cert)
	}
	_, err := leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: chain, DNSName: ep.host})
	if err == nil {
		return true, "Zertifikatskette und Servername gültig.", true
	}
	var problems []string
	if leaf.VerifyHostname(ep.host) != nil {
		problems = append(problems, "Servername stimmt nicht überein")
	}
	_, err = leaf.Verify(x509.VerifyOptions{Roots: roots, Intermediates: chain})
	if err != nil {
		var unknown x509.UnknownAuthorityError
		// Some system verifiers report a generic chain error on a self-signed
		// server leaf. Confirm the self-signature independently. Never infer it
		// from the issuer's name alone or treat any verifier error as pinnable.
		selfSigned := bytes.Equal(leaf.RawIssuer, leaf.RawSubject) && leaf.CheckSignature(leaf.SignatureAlgorithm, leaf.RawTBSCertificate, leaf.Signature) == nil
		switch {
		case selfSigned:
			problems = append(problems, "Selbstsigniertes Serverzertifikat")
		case errors.As(err, &unknown):
			problems = append(problems, "Aussteller nicht vertrauenswürdig")
		default:
			return false, "Zertifikatskette ungültig.", false
		}
	}
	if len(problems) == 0 {
		return false, "Zertifikat nicht gültig.", false
	}
	return false, strings.Join(problems, " · "), true
}

// Diagnostic handshake only. No HTTP, context, keys or tokens are sent.
// Evaluate ordinary PKI and any existing pin independently for the display.
func inspectCertificate(ctx context.Context, id string, c config) certificateReport {
	r := certificateReport{Module: id}
	ep, err := c.endpoint(id)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	r.Address = ep.address
	r.Previous = c.pins[ep.address].SHA256
	roots, err := rootsFor(ep.ca)
	if err != nil {
		r.Error = err.Error()
		return r
	}
	var certs []*x509.Certificate
	tlsCfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: ep.host, InsecureSkipVerify: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) == 0 {
				return errPinInvalid
			}
			certs = s.PeerCertificates
			return nil
		}}
	dial := tls.Dialer{Config: tlsCfg, NetDialer: &net.Dialer{Timeout: 5 * time.Second}}
	conn, err := dial.DialContext(ctx, "tcp", ep.address)
	if err != nil {
		r.Error = "TLS-Verbindung fehlgeschlagen. Adresse und Erreichbarkeit prüfen."
		return r
	}
	conn.Close()
	r.certificateInfo = infoFor(ep.address, certs[0])
	r.raw = certs[0].Raw
	r.Regular, r.Result, r.CanPin = regularVerification(certs, ep, roots)
	r.Allowed = r.Regular
	if r.Previous != "" {
		r.Allowed = r.Previous == r.SHA256 && eligibleLeaf(certs[0], time.Now()) == nil
	}
	r.CanPin = r.CanPin && r.Previous != r.SHA256
	return r
}
