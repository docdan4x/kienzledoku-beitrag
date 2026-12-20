package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Only present in a go test -c executable. Allows testing the actual Record
// process protocol with synthetic URLs and without touching system settings.
func TestMain(m *testing.M) {
	if path := os.Getenv("KD_TEST_SYSTEM_FILE"); path != "" {
		if len(os.Args) == 2 && os.Args[1] == "--test-datenpflege-link" {
			cfg, err := loadConfig(path)
			if err != nil {
				panic(err)
			}
			link, err := readLaunchURL(os.Stdin)
			if err != nil {
				panic(err)
			}
			if err = dispatchWithBrowser(cfg, link, func(u string) error { fmt.Println(u); return nil }); err != nil {
				panic(err)
			}
			return
		}
		if len(os.Args) == 2 && os.Args[1] == "--test-browser" {
			server := httptest.NewUnstartedServer(nil)
			token := "synthetic-ui-test"
			stop := make(chan struct{}, 1)
			host := server.Listener.Addr().String()
			server.Config.Handler = newSettingsHandler(path, host, token, stop)
			server.Start()
			fmt.Println(server.URL + "/#" + token)
			<-stop
			server.Close()
			return
		}
		if err := run(path, os.Args[1:], os.Stdin, os.Stdout); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func synthetic() config {
	c := defaults()
	c.Modules["record"] = moduleConfig{Enabled: true, Mode: "local"}
	c.T2med.Target = "https://test.invalid:16567/aps/fhir/api/r4"
	return c
}

func TestRecordRoutes(t *testing.T) {
	c := synthetic()
	fields := url.Values{"kontextId": {"ctx+/="}, "oAuthToken": {"token+%&="}, "fhirBasisUrl": {c.T2med.Target}}
	query := fields.Encode()
	def := "kienzledoku://?" + query
	old := "kienzledoku://record?" + query
	for _, s := range []string{def, def + "&aktion=record", def + "&action=record", old} {
		a, err := parseActivation(s, c.T2med)
		if err != nil || a.module != "record" || a.link != old {
			t.Fatalf("incompatible with Record: %v", err)
		}
	}
	for _, id := range moduleIDs {
		for _, spell := range []string{"aktion", "action"} {
			a, err := parseActivation(def+"&"+spell+"="+id, c.T2med)
			if err != nil || a.module != id || a.fields["oAuthToken"] != "token+%&=" {
				t.Fatalf("routing %s: %v", id, err)
			}
		}
	}
	for _, s := range []string{def + "&action=unknown", def + "&aktion=ocr&action=record", def + "&action=record&action=record", def + "&kontextId=x", def + "&oAuthToken=t", old + "&aktion=sms", def + "#x", def + "&action=%0A", strings.Replace(def, "test.invalid", "bad.invalid", 1), strings.Replace(old, "//record", "//user@record", 1), strings.Replace(old, "//record", "//record/extra", 1), strings.Replace(old, "kienzledoku:", "kienzledoku-record:", 1)} {
		if _, e := parseActivation(s, c.T2med); e == nil {
			t.Errorf("accepted unexpected %s", s)
		}
	}
	c.T2med.LaunchURLs = []string{"https://localhost:16567/aps/fhir/api/r4"}
	if a, e := parseActivation(strings.Replace(def, "test.invalid", "localhost", 1), c.T2med); e != nil || a.link != old {
		t.Fatal("explicit alias")
	}
	if e := dispatch(c, def+"&aktion=ocr"); e == nil || !strings.Contains(e.Error(), "deaktiviert") {
		t.Fatal("inactive module accepted")
	}
}
func TestProxyPolicy(t *testing.T) {
	c := synthetic()
	p := proxyConfig{Target: c.T2med.Target}
	if err := c.checkProxy("record", p); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []proxyConfig{{Target: "https://other.invalid/aps/fhir/api/r4"}, {Target: p.Target, CAFile: "/tmp/other"}} {
		if c.checkProxy("record", bad) == nil {
			t.Fatal("unapproved proxy configuration")
		}
	}
	if c.checkProxy("sms", p) == nil {
		t.Fatal("inactive module")
	}
	c.T2med.AllowInsecureTLS = true
	p.AllowInsecureTLS = true
	if c.checkProxy("record", p) != nil {
		t.Fatal("legacy Record handshake rejected")
	}
	c.Modules["ocr"] = moduleConfig{Enabled: true, Mode: "local"}
	if c.checkProxy("ocr", p) == nil {
		t.Fatal("TLS exception inherited")
	}
}

func TestConfiguration(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "kienzledoku.toml")
	legacy := filepath.Join(root, "config.toml")
	t.Setenv("KIENZLEDOKU_CONFIG_DIR", root)
	write := func(path, s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	old := "[connection]\nmode = 'connect'\ntarget='https://test.invalid:16567/aps/fhir/api/r4'\n[commander]\ntoken_file='do-not-import'\n"
	write(legacy, old)
	call := func(args ...string) error { return run(path, args, strings.NewReader(""), io.Discard) }
	if call("--import-record") != nil || call("--import-record") == nil || call("--init") == nil {
		t.Fatal("import must create only")
	}
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte("do-not-import")) {
		t.Fatal("imported unrelated settings")
	}
	write(path, string(raw)+"\n[record.settings]\noption = 'untouched'\n")
	s, e := readSnapshot(path)
	if e != nil {
		t.Fatal(e)
	}
	if call("--disable", "record") != nil || call("--enable", "sms") != nil || call("--check") != nil {
		t.Fatal("CLI")
	}
	if _, err := saveConfig(path, s.Revision, s.Config); err != errConflict {
		t.Fatal("lost update")
	}
	loaded, e := loadConfig(path)
	if e != nil || loaded.Modules["record"].Enabled || !loaded.Modules["sms"].Enabled || loaded.Modules["record"].Settings["option"] != "untouched" {
		t.Fatal("module round trip")
	}
	j, _ := json.Marshal(loaded)
	if bytes.Contains(j, []byte("untouched")) {
		t.Fatal("private fields visible")
	}
	if call("--enable", "ocr") == nil {
		t.Fatal("missing server URL")
	}
	write(legacy, strings.Replace(old, "connect'", "direct'", 1))
	if _, e := fromRecord(); e == nil {
		t.Fatal("direct mode imported")
	}
	write(path, string(raw)+"\n[unknown]\noption=1")
	if call("--check") == nil {
		t.Fatal("unexpected TOML section")
	}
}

func TestWebSettings(t *testing.T) {
	host := "127.0.0.1:8089"
	s := newSettingsHandler(filepath.Join(t.TempDir(), "kienzledoku.toml"), host, "local-test", make(chan struct{}, 1))
	t.Setenv("KIENZLEDOKU_CONFIG_DIR", t.TempDir())
	body, _ := json.Marshal(map[string]any{"revision": "", "config": synthetic()})
	request := func(addr, token, origin string, data []byte) int {
		req := httptest.NewRequest(http.MethodPost, "/api/config", bytes.NewReader(data))
		req.Host = addr
		req.Header.Set("X-Connect-Session", token)
		req.Header.Set("Origin", origin)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		s.ServeHTTP(rec, req)
		return rec.Code
	}
	origin := "http://" + host
	if request("other.invalid", s.token, origin, body) != 403 || request(host, "", origin, body) != 403 || request(host, s.token, "https://other.invalid", body) != 403 {
		t.Fatal("unauthenticated update")
	}
	if request(host, s.token, origin, append(body, body...)) != 400 || request(host, s.token, origin, body) != 200 || request(host, s.token, origin, body) != 409 {
		t.Fatal("write protection")
	}
}

func TestSharedCDN(t *testing.T) {
	u, _ := targetURL(synthetic().T2med.Target)
	for _, id := range moduleIDs {
		mode := proxyMode("serve-" + id + "-stdio")
		if id == "record" {
			mode = recordProxy
		}
		permitted := id == "ocr" || id == "befundwand" || id == "datenpflege"
		tr := transportFunc(func(r *http.Request) (*http.Response, error) {
			if !permitted || r.URL.String() != "https://test.invalid:15444/cdn/file" || r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("X-Api-Key") != "" || r.Header.Get("Cookie") != "" || r.Header.Get(capabilityHeader) != "" {
				t.Fatal("wrong CDN destination or headers")
			}
			return &http.Response{StatusCode: 200, Body: http.NoBody, Header: make(http.Header)}, nil
		})
		req := httptest.NewRequest("GET", "/_cdn/cdn/file", nil)
		req.Host = "local"
		req.Header.Set(capabilityHeader, "cap")
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set("X-API-Key", "old")
		req.Header.Set("Cookie", "local")
		res := httptest.NewRecorder()
		proxyWithCDN(mode, u, "cap", "local", tr, 15444).ServeHTTP(res, req)
		if (res.Code == 200) != permitted {
			t.Fatalf("CDN %s status %d", id, res.Code)
		}
	}
}

func TestModuleHandoff(t *testing.T) {
	if filepath.Separator != '/' {
		t.Skip("uses a POSIX fixture")
	}
	dir := t.TempDir()
	exe := filepath.Join(dir, "module starter")
	source := `#!/bin/sh
set -eu
[ "$#" -eq 2 ]
[ "$1" = "--from-connect" ]
[ "$2" = "--deep-link-stdin" ]
[ -x "$KIENZLEDOKU_CONNECT_BINARY" ]
[ -n "$KIENZLEDOKU_CONFIG" ]
cat > "$KIENZLEDOKU_MODULE"
`
	if err := os.WriteFile(exe, []byte(source), 0700); err != nil {
		t.Fatal(err)
	}
	c := synthetic()
	for _, id := range []string{"sms", "befundwand"} {
		m := c.Modules[id]
		m.Enabled = true
		m.Adapter = exe
		if id == "befundwand" {
			m.Mode = "local"
		}
		if m.Mode == "server" {
			m.URL = "https://module.invalid:8443"
		}
		c.Modules[id] = m
		if err := c.validate(); err != nil {
			t.Fatal(err)
		}
		q := url.Values{"action": {id}, "oAuthToken": {"token+%/="}, "kontextId": {"abc+"}, "fhirBasisUrl": {c.T2med.Target}}
		if err := dispatch(c, "kienzledoku://?"+q.Encode()); err != nil {
			t.Fatal(id, err)
		}
		data, err := os.ReadFile(filepath.Join(dir, id))
		if err != nil {
			t.Fatal(err)
		}
		q.Del("action")
		q.Set("aktion", id)
		if string(data) != "kienzledoku://?"+q.Encode() {
			t.Fatal("unexpected adapter payload", id)
		}
	}
}
