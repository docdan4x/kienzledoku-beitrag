package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

const dpListed = `{"ok":true,"devices":[{"number":1,"tablet":"pad-a","label":"A","paired":true,"revision":"R-1"},{"number":8,"tablet":"pad-b","label":"B","paired":true,"revision":"R-2"}]}`

func dpFixture(t *testing.T, run func(string, map[string]any, http.ResponseWriter)) (*fixture, config) {
	t.Helper()
	leaf := newLeaf(t)
	srv := newFixture(t, leaf, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.Header.Get("Content-Type") != "application/json" || r.Header.Get("X-KienzleDoku-Connect") != "datenpflege/1.1" || r.URL.RawQuery != "" {
			t.Error("wrong protocol")
		}
		for _, key := range []string{"Authorization", "X-API-Key", "Cookie", "Origin", "Sec-Fetch-Site", "Referer", "X-Connect-Session"} {
			if len(r.Header.Values(key)) != 0 {
				t.Errorf("unexpected header %s", key)
			}
		}
		var body map[string]any
		if json.NewDecoder(r.Body).Decode(&body) != nil {
			t.Error("invalid JSON")
			return
		}
		for k := range body {
			if k == "workstation" || (r.URL.Path != "/launch.php" && (k == "oAuthToken" || k == "kontextId" || k == "fhirBasisUrl")) {
				t.Errorf("leaked field %s", k)
			}
		}
		w.Header().Set("Content-Type", "application/json")
		run(r.URL.Path, body, w)
	})
	c := synthetic()
	c.Modules["datenpflege"] = moduleConfig{Mode: "server", Enabled: true, URL: srv.URL, Service: &serviceRole{Enabled: true}}
	c.pins = map[string]certificatePin{srv.Listener.Addr().String(): testPin(leaf)}
	return srv, c
}

func dpLink(c config, extra string) string {
	return "kienzledoku://?aktion=datenpflege&kontextId=ctx&fhirBasisUrl=" + url.QueryEscape(c.T2med.Target) + "&oAuthToken=test%2B%26" + extra
}

func TestDPSharedSelection(t *testing.T) {
	var result dpResponse
	if json.Unmarshal([]byte(dpListed), &result) != nil {
		t.Fatal("fixture")
	}
	rows := result.Devices
	m := moduleConfig{Devices: []tabletDevice{{"1", "pad-b", "legacy"}}, DefaultDevice: "1"}
	for _, tc := range []struct {
		module       moduleConfig
		list         []practiceDevice
		number, want string
	}{
		{moduleConfig{}, nil, "", ""},
		{moduleConfig{}, rows, "", ""},
		{moduleConfig{}, rows[:1], "", "pad-a"},
		{moduleConfig{}, rows[:1], "2", ""},
		{moduleConfig{}, rows, "8", "pad-b"},
		{m, rows, "", "pad-b"},
		{m, rows, "1", "pad-b"},
		{m, rows, "8", "pad-b"},
		{m, rows[:1], "1", ""},
		{m, rows[:1], "", ""},
		{moduleConfig{DefaultTablet: "old"}, rows[:1], "", ""},
		{moduleConfig{DefaultTablet: "old"}, rows[:1], "1", "pad-a"},
		{moduleConfig{DefaultTablet: "pad-a"}, rows, "", "pad-a"},
		{moduleConfig{DefaultTablet: "pad-b"}, rows, "1", "pad-a"},
	} {
		got, err := tc.module.selectTablet(tc.list, tc.number)
		if (err == nil) != (tc.want != "") || got.Tablet != tc.want {
			t.Errorf("number %q want %q got %q (%v)", tc.number, tc.want, got.Tablet, err)
		}
	}
}

func TestDPConfigNoKey(t *testing.T) {
	c := synthetic()
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	s, err := saveConfig(path, "", c)
	if err != nil {
		t.Fatal(err)
	}
	input := `{"changes":[{"module":"datenpflege","role":"workstation","enabled":true,"url":"https://practice.invalid:8444"}]}`
	var plan bytes.Buffer
	if err = run(path, []string{"--plan-roles"}, strings.NewReader(input), &plan); err != nil {
		t.Fatal(err)
	}
	var res struct{ Revision string }
	if json.Unmarshal(plan.Bytes(), &res) != nil || res.Revision == "" {
		t.Fatal("missing revision")
	}
	if err = run(path, []string{"--apply-roles"}, strings.NewReader(`{"revision":"`+res.Revision+`",`+input[1:]), &plan); err != nil {
		t.Fatal(err)
	}
	s, err = readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	m := s.Config.Modules["datenpflege"]
	if !m.Enabled || m.Workstation != "" || len(m.Devices) != 0 || m.DefaultTablet != "" {
		t.Fatal("expected standalone workstation")
	}
	id, yes := "pad-a", true
	a := roleChange{Role: workstationRole, Module: "datenpflege", Enabled: &yes, DefaultTablet: &id}
	m, err = a.apply(m)
	if err != nil {
		t.Fatal(err)
	}
	a.DefaultDevice = &id
	if _, err = a.apply(m); err == nil {
		t.Fatal("conflicting defaults")
	}
	s.Config.Modules["datenpflege"] = m
	s, err = saveConfig(path, s.Revision, s.Config)
	if err != nil || s.Config.Modules["datenpflege"].DefaultTablet != "pad-a" {
		t.Fatal("did not preserve stable ID", err)
	}
	raw, _ := os.ReadFile(path)
	if strings.Contains(string(raw), "workstation =") || !strings.Contains(string(raw), "default_tablet") || strings.Contains(string(raw), "datenpflege.key") {
		t.Fatal("wrong settings")
	}
}

func TestDatenpflegeDirectHTTPS(t *testing.T) {
	var launches atomic.Int32
	srv, c := dpFixture(t, func(path string, data map[string]any, w http.ResponseWriter) {
		switch path {
		case "/devices.php":
			if len(data) != 1 || data["action"] != "list" {
				t.Error("wrong list request")
			}
			fmt.Fprint(w, dpListed)
		case "/pairing.php":
			if len(data) != 2 || data["action"] != "status" || data["tablet"] == nil {
				t.Error("wrong status request")
			}
			fmt.Fprint(w, `{"ok":true,"paired":true}`)
		case "/launch.php":
			n := launches.Add(1)
			if len(data) != 4 || data["oAuthToken"] != "test+&" || data["kontextId"] != "ctx" || data["fhirBasisUrl"] != "https://test.invalid:16567/aps/fhir/api/r4" {
				t.Error("unexpected launch")
			}
			if n == 1 && data["tablet"] != "pad-b" || n == 2 && data["tablet"] != "pad-a" {
				t.Error("wrong device")
			}
			switch n {
			case 3:
				w.WriteHeader(409)
				fmt.Fprint(w, `{"ok":false,"code":"BUSY","message":"secret"}`)
				return
			case 4:
				w.WriteHeader(409)
				fmt.Fprint(w, `{"ok":false,"code":"OFFLINE","message":"secret"}`)
				return
			case 5:
				w.Header().Set("Location", "/again")
				w.WriteHeader(307)
				return
			case 6:
				fmt.Fprint(w, `{"ok":true}`)
				return
			}
			w.WriteHeader(201)
			fmt.Fprint(w, `{"ok":true}`)
		default:
			t.Error("followed redirect")
		}
	})
	m := c.Modules["datenpflege"]
	m.Workstation = "desk"
	m.DefaultDevice = "2"
	m.Devices = []tabletDevice{{"2", "pad-b", "Old"}}
	c.Modules["datenpflege"] = m
	start := func(extra string) error {
		return dispatchWithBrowser(c, dpLink(c, extra), func(string) error { t.Fatal("opened browser"); return nil })
	}
	if err := start("&geraet=3"); !errors.Is(err, errDPGone) || srv.calls.Load() != 1 {
		t.Fatal("unknown target", err)
	}
	for _, extra := range []string{"", "&geraet=1"} {
		if e := start(extra); e != nil {
			t.Fatal(e)
		}
	}
	for i := 3; i <= 6; i++ {
		err := start("&geraet=8")
		if err == nil || strings.Contains(err.Error(), "secret") || int(launches.Load()) != i || (i == 3 && !errors.Is(err, errDPBusy)) || (i == 4 && !strings.Contains(err.Error(), "nicht bereit")) {
			t.Fatal("repeated or misclassified launch", i, err)
		}
	}
	n := srv.calls.Load()
	changed := newLeaf(t)
	srv.leaf.Store(&changed)
	if err := start(""); !errors.Is(err, errPinMismatch) || srv.calls.Load() != n {
		t.Fatal("changed certificate was not blocked", err)
	}
}

func TestDPListValidation(t *testing.T) {
	var response atomic.Value
	server, c := dpFixture(t, func(path string, data map[string]any, w http.ResponseWriter) {
		if path != "/devices.php" {
			t.Error("unexpected request")
		}
		raw := response.Load().(string)
		if raw == "redirect" {
			w.Header().Set("Location", "/again")
			w.WriteHeader(307)
			return
		}
		fmt.Fprint(w, raw)
	})
	d, err := newDPClient(c)
	if err != nil {
		t.Fatal(err)
	}
	for _, raw := range []string{`{}`, `{"ok":true}`, `{"ok":true,"devices":null}`, strings.Replace(dpListed, "pad-b", "pad-a", 1), strings.Replace(dpListed, ":8", ":1", 1), strings.Replace(dpListed, "pad-b", "../x", 1), strings.Replace(dpListed, "R-1", "", 1), strings.Replace(dpListed, "true,\"revision", "null,\"revision", 1), strings.Repeat("x", 2<<20+1), "redirect"} {
		response.Store(raw)
		n := server.calls.Load()
		if _, err := d.list(context.Background()); err == nil || server.calls.Load() != n+1 {
			t.Error("invalid list accepted or retried")
		}
	}
	var many []map[string]any
	for i := 1; i <= 999; i++ {
		many = append(many, map[string]any{"tablet": fmt.Sprint("ipad-", i), "number": i, "label": "iPad", "paired": false, "revision": "opaque"})
	}
	data, _ := json.Marshal(map[string]any{"ok": true, "devices": many})
	response.Store(string(data))
	if items, e := d.list(context.Background()); e != nil || len(items) != 999 {
		t.Fatal("large list", e)
	}
	c.pins = nil
	client, _ := newDPClient(c)
	n := server.calls.Load()
	if _, err := client.list(context.Background()); err == nil || server.calls.Load() != n {
		t.Fatal("untrusted request reached server")
	}
}

func localDP(t *testing.T, h settingsHandler, path string, body any, want int) map[string]any {
	t.Helper()
	buf, _ := json.Marshal(body)
	req := httptest.NewRequest(http.MethodPost, "/api/"+path, bytes.NewReader(buf))
	req.Host = h.host
	req.Header.Set("Origin", "http://"+h.host)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Connect-Session", h.token)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	if w.Code != want {
		t.Fatalf("%s: got %d instead of %d", path, w.Code, want)
	}
	var result map[string]any
	if json.Unmarshal(w.Body.Bytes(), &result) != nil || strings.Contains(w.Body.String(), "SENSITIVE") || strings.Contains(w.Body.String(), strings.Repeat("a", 32)) {
		t.Fatal("unfiltered response")
	}
	return result
}

func TestDPProtectedDirectory(t *testing.T) {
	var deleted atomic.Int32
	srv, c := dpFixture(t, func(path string, data map[string]any, w http.ResponseWriter) {
		if path != "/devices.php" {
			t.Error("wrong endpoint")
		}
		switch data["action"] {
		case "list":
			fmt.Fprint(w, dpListed)
		case "add":
			if data["number"] != float64(43) || data["label"] != "Empfang" || len(data) != 3 {
				t.Error("bad fields")
			}
			fmt.Fprint(w, `{"ok":true,"device":{"tablet":"ipad-c","label":"Empfang","revision":"R/3","number":43,"paired":false,"token":"SENSITIVE"}}`)
		case "delete":
			if len(data) != 4 || data["tablet"] != "pad-b" || data["confirm"] != true || data["revision"] != "R-2" {
				t.Error("wrong delete")
			}
			switch deleted.Add(1) {
			case 1:
				w.WriteHeader(409)
				fmt.Fprint(w, `{"ok":false,"code":"STALE","message":"SENSITIVE"}`)
			case 2:
				w.WriteHeader(409)
				fmt.Fprint(w, `{"ok":false,"code":"BUSY"}`)
			case 3:
				fmt.Fprint(w, `{"ok":true}`)
			default:
				t.Error("retried delete")
			}
		default:
			t.Error("unknown op")
		}
	})
	h, s := testSettings(t, c)
	// saveConfig only preserves pins already on disk. Pin via the reviewed API.
	a, reports := reviewed(t, h, s, "datenpflege")
	a.Approvals = []approval{{"datenpflege", reports[0].Review}}
	s, err := h.approve(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	act := func(body map[string]any, want int) map[string]any {
		body["revision"] = s.Revision
		return localDP(t, h, "devices", body, want)
	}
	for _, raw := range []string{"", "wrong"} {
		req := httptest.NewRequest("POST", "/api/devices", strings.NewReader(`{"action":"list"}`))
		req.Host = h.host
		req.Header.Set("Origin", "http://"+h.host)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Connect-Session", raw)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal("missing loopback protection")
		}
		req.Header.Set("X-Connect-Session", h.token)
		req.Header.Set("Origin", "https://wrong.invalid")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal("origin accepted")
		}
	}
	localDP(t, h, "devices", map[string]string{"action": "list", "revision": "old"}, 409)
	for _, v := range []map[string]any{
		{"action": "add", "label": "<html>"}, {"action": "add", "number": 1000, "label": "X"}, {"action": "add", "number": 0, "label": "X"},
		{"action": "delete", "tablet": "pad-b", "deviceRevision": "R-2"}, {"action": "delete", "tablet": "pad-b", "confirm": true},
		{"action": "list", "url": "https://other.invalid"}, {"action": "list", "workstation": "desk"},
	} {
		act(v, 400)
	}
	if srv.calls.Load() != 0 {
		t.Fatal("bad request reached server")
	}
	if len(act(map[string]any{"action": "list"}, 200)["devices"].([]any)) != 2 {
		t.Fatal("wrong list")
	}
	act(map[string]any{"action": "add", "label": "Empfang", "number": 43}, 200)
	del := map[string]any{"action": "delete", "tablet": "pad-b", "deviceRevision": "R-2", "confirm": true}
	if act(del, 409)["error"] != errDPStale.Error() || act(del, 409)["error"] != errDPBusy.Error() || act(del, 200)["ok"] != true || deleted.Load() != 3 {
		t.Fatal("deletion")
	}
}

func TestDPPairOnly(t *testing.T) {
	var starts atomic.Int32
	srv, c := dpFixture(t, func(path string, data map[string]any, w http.ResponseWriter) {
		switch path {
		case "/devices.php":
			fmt.Fprint(w, dpListed)
		case "/pairing.php":
			if data["tablet"] != "pad-b" {
				t.Error("wrong tablet")
			}
			switch data["action"] {
			case "start", "renew":
				if data["action"] == "renew" && data["ticket"] != strings.Repeat("a", 32) {
					t.Error("ticket mismatch")
				}
				starts.Add(1)
				fmt.Fprintf(w, `{"ok":true,"paired":false,"ticket":"%s","pin":"012345","expires":2000000000}`, strings.Repeat("a", 32))
			case "cancel":
				fmt.Fprint(w, `{"ok":true,"paired":false,"stale":true}`)
			case "status":
				fmt.Fprint(w, `{"ok":true,"paired":false}`)
			default:
				t.Error("unexpected pairing request")
			}
		default:
			t.Error("unpaired patient launch")
		}
	})
	h, s := testSettings(t, c)
	a, rr := reviewed(t, h, s, "datenpflege")
	a.Approvals = []approval{{"datenpflege", rr[0].Review}}
	s, err := h.approve(context.Background(), a)
	if err != nil {
		t.Fatal(err)
	}
	var opened bool
	abort := errors.New("mock browser")
	err = dispatchWithBrowser(s.Config, dpLink(c, "&geraet=8"), func(link string) error {
		if !strings.HasPrefix(link, "http://127.0.0.1:") || !strings.Contains(link, "/pairing#") || strings.Contains(link, "ctx") || strings.Contains(link, "test+") {
			t.Fatal("link")
		}
		opened = true
		return abort
	})
	if !opened || err == nil || srv.calls.Load() != 2 {
		t.Fatal("pair-only flow")
	}
	h.pairOnly = &pairScope{s.Revision, practiceDevice{Tablet: "pad-b", Label: "B"}}
	localDP(t, h, "devices", map[string]any{"action": "list", "revision": s.Revision}, 403)
	localDP(t, h, "config", map[string]any{}, 403)
	localDP(t, h, "pairing", map[string]any{"action": "start", "tablet": "pad-a"}, 403)
	localDP(t, h, "pairing", map[string]any{"action": "start", "number": "1"}, 403)
	res := localDP(t, h, "pairing", map[string]any{"action": "start"}, 200)
	if res["ticket"] != nil || res["dialog"] == "" || res["pin"] != "012345" || res["url"] != srv.URL+"/pair.php?tablet=pad-b" || !strings.HasPrefix(res["qr"].(string), "data:image/png;base64,") {
		t.Fatal("bad challenge")
	}
	fresh := localDP(t, h, "pairing", map[string]any{"action": "renew", "dialog": res["dialog"]}, 200)
	localDP(t, h, "pairing", map[string]any{"action": "cancel", "dialog": res["dialog"]}, 409)
	localDP(t, h, "pairing", map[string]any{"action": "cancel", "dialog": fresh["dialog"]}, 200)
	if starts.Load() != 2 || srv.calls.Load() != 5 {
		t.Fatal("wrong number of pairing requests")
	}
}
