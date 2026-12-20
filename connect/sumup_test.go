package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestWebLaunchEndToEnd(t *testing.T) {
	for _, id := range []string{"ocr", "sumup", "befundwand"} {
		t.Run(id, func(t *testing.T) {
			dir := t.TempDir()
			for _, key := range []string{"HOME", "XDG_CONFIG_HOME", "AppData"} {
				t.Setenv(key, dir)
			}
			cert := newLeaf(t)
			code := base64.RawURLEncoding.EncodeToString([]byte("0123456789abcdef0123456789abcdef"))
			header := map[string]string{"sumup": "X-SumUp-Request", "ocr": "X-OCR-Request", "befundwand": "X-Befundwand-Request"}[id]
			c := synthetic()
			fields := map[string]string{"kontextId": "ctx+1", "fhirBasisUrl": c.T2med.Target, "oAuthToken": "sensitive+/="}
			server := newFixture(t, cert, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "POST" || r.URL.RequestURI() != "/api/launch" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get(header) != "1" || r.Header.Get("X-API-Key") != "" || r.Header.Get("Authorization") != "" {
					t.Error("wrong launch headers or path")
				}
				if (len(r.Header.Get("X-Befundwand-Client")) == 43) != (id == "befundwand") {
					t.Error("unexpected workstation identifier")
				}
				var got map[string]string
				if json.NewDecoder(r.Body).Decode(&got) != nil || !reflect.DeepEqual(got, fields) {
					t.Error("unexpected launch fields")
				}
				fmt.Fprintf(w, `{"code":"%s"}`, code)
			})
			c.Modules[id] = moduleConfig{Enabled: true, Mode: "server", URL: server.URL, Service: &serviceRole{Enabled: true}}
			h, s := testSettings(t, c)
			data := url.Values{"aktion": {id}}
			for name, v := range fields {
				data.Set(name, v)
			}
			link := "kienzledoku://?" + data.Encode()
			opens := 0
			open := func(got string) error {
				opens++
				if got != server.URL+"/#"+code || strings.Contains(got, "sensitive") {
					t.Error("wrong browser URL")
				}
				return nil
			}
			if err := dispatchWithBrowser(s.Config, link, open); err == nil {
				t.Fatal("untrusted connection accepted")
			}
			if server.calls.Load() != 0 || opens != 0 {
				t.Fatal("HTTP sent before trust")
			}
			a, _ := reviewed(t, h, s, id)
			saved, err := h.approve(context.Background(), a)
			if err != nil {
				t.Fatal(err)
			}
			if e := run(h.path, []string{"--test", id}, nil, io.Discard); e != nil {
				t.Fatal(e)
			}
			if err = dispatchWithBrowser(saved.Config, link, open); err != nil {
				t.Fatal(err)
			}
			if server.calls.Load() != 1 || opens != 1 {
				t.Fatal("launch count")
			}
			replacement := newLeaf(t)
			server.leaf.Store(&replacement)
			if err = dispatchWithBrowser(saved.Config, link, open); err == nil || strings.Contains(err.Error(), "sensitive") {
				t.Fatal("changed certificate accepted or data disclosed")
			}
			for _, bad := range []string{strings.Replace(link, "test.invalid", "unknown.invalid", 1), link + "&action=other", link + "&oAuthToken=second", strings.Replace(link, "oAuthToken=", "unknown=", 1)} {
				if dispatchWithBrowser(saved.Config, bad, open) == nil {
					t.Fatal("invalid activation accepted")
				}
			}
			if server.calls.Load() != 1 || opens != 1 {
				t.Fatal("credential handoff after certificate change")
			}
		})
	}
}

func TestSumUpContractFailures(t *testing.T) {
	fields := map[string]string{"kontextId": "ctx", "oAuthToken": "fake", "fhirBasisUrl": synthetic().T2med.Target}
	good := strings.Repeat("A", 43)
	for _, tc := range []struct {
		status int
		body   string
	}{
		{302, `{"code":"` + good + `"}`}, {307, `{}`}, {308, `{}`}, {400, "private patient message"}, {500, "private patient message"},
		{200, `{"code":"` + good + `="}`}, {200, `{"code":"` + good[:42] + `"}`}, {200, `{"code":"` + good[:42] + `B"}`},
		{200, `{"code":"` + good + `","code":"` + good + `"}`}, {200, `{"code":"` + good + `"}{}`},
		{200, `{"code":"` + good + `"}` + strings.Repeat(" ", 2048)}, {200, `{"code":"../../malformed"}`},
	} {
		calls := 0
		tr := transportFunc(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: tc.status, Header: http.Header{"Location": {"https://elsewhere.invalid/"}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
		})
		link, err := webBrowserURL("sumup", "https://sumup.invalid:7868", fields, tr)
		if link != "" || err == nil || calls != 1 || strings.Contains(err.Error(), "private") {
			t.Fatal("invalid response, redirect followed or sensitive message returned")
		}
	}
	for _, raw := range []string{"http://test.invalid", "https://user:pass@bad.invalid", "https://bad.invalid:0", "https://bad.invalid:99999", "https://bad.invalid/api", "https://bad.invalid#fragment", "https://bad.invalid?x=1", "https://bad.invalid/%2f"} {
		if _, err := webBrowserURL("sumup", raw, fields, transportFunc(func(*http.Request) (*http.Response, error) { t.Fatal("attempt to use invalid origin"); return nil, nil })); err == nil {
			t.Fatal("bad origin accepted")
		}
	}
}

func TestSumUpLocalStdio(t *testing.T) {
	cert := newLeaf(t)
	server := newFixture(t, cert, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/aps/fhir/api/r4/Encounter/test" || r.Header.Get("Authorization") != "Bearer test" || r.Header.Get("X-API-Key") != apiKey || r.Header.Get(capabilityHeader) != "" {
			t.Error("unexpected upstream request")
		}
	})
	c := synthetic()
	c.T2med.Target = server.URL + "/aps/fhir/api/r4"
	c.T2med.CDNPort = newFixture(t, cert, nil).port()
	c.Modules["sumup"] = moduleConfig{Enabled: true, Mode: "local"}
	h, s := testSettings(t, c)
	a, _ := reviewed(t, h, s, "t2med")
	a.Approvals = a.Approvals[:1]
	if _, e := h.approve(context.Background(), a); e != nil {
		t.Fatal(e)
	}
	if err := run(h.path, []string{"--test", "sumup"}, nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	for _, request := range []string{"{}", fmt.Sprintf(`{"target":%q,"ca_file":"","allow_insecure_tls":false}`, c.T2med.Target)} {
		in, w := io.Pipe()
		r, out := io.Pipe()
		done := make(chan error, 1)
		go func() { err := run(h.path, []string{"serve-sumup-stdio"}, in, out); out.Close(); done <- err }()
		fmt.Fprintln(w, request)
		var session struct{ URL, Token string }
		if err := json.NewDecoder(r).Decode(&session); err != nil || len(session.Token) < 32 {
			t.Fatal("invalid handshake")
		}
		client := http.Client{Timeout: 4 * time.Second}
		req, _ := http.NewRequest("GET", session.URL+"/Encounter/test", nil)
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set(capabilityHeader, session.Token)
		result, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		result.Body.Close()
		if result.StatusCode != 200 {
			t.Fatal("proxy failure", result.StatusCode)
		}
		w.Close()
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("proxy did not stop")
		}
	}
	if server.calls.Load() != 2 {
		t.Fatal("wrong request count")
	}
}
