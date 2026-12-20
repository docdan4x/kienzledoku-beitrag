package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestRolesIndependent(t *testing.T) {
	for _, id := range []string{"ocr", "sumup", "befundwand", "datenpflege"} {
		t.Run(id, func(t *testing.T) {
			c := synthetic()
			m := moduleConfig{Mode: "server", Enabled: true, URL: "https://127.0.0.1:8444", Service: &serviceRole{Enabled: true}}
			if id == "datenpflege" {
				m.Workstation = "desk"
				m.DefaultDevice = "1"
				m.Devices = []tabletDevice{{"1", "ipad", "Zimmer 1"}}
			}
			c.Modules[id] = m
			h, _ := testSettings(t, c)
			call := func(args ...string) error { return run(h.path, args, strings.NewReader("{}\n"), io.Discard) }
			for _, step := range []struct {
				role        string
				ws, service bool
			}{
				{"", true, true}, {"workstation", false, true}, {"service", false, false}, {"workstation", true, false}, {"service", true, true},
			} {
				if step.role != "" {
					enable := (step.role == "service" && step.service) || (step.role == "workstation" && step.ws)
					verb := "--disable"
					if enable {
						verb = "--enable"
					}
					if err := call(verb, id, step.role); err != nil {
						t.Fatal(err)
					}
				}
				if (call("--check-role", id, "workstation") == nil) != step.ws || (call("--check-role", id, "service") == nil) != step.service {
					t.Fatalf("wrong role %+v", step)
				}
				if (call("serve-"+id+"-stdio") == nil) != step.service || (call("--test", id, "service") == nil) != step.service {
					t.Fatalf("wrong service access %+v", step)
				}
				loaded, err := loadConfig(h.path)
				if err != nil {
					t.Fatal(err)
				}
				got := loaded.Modules[id]
				if got.URL != m.URL || got.Workstation != m.Workstation || len(got.Devices) != len(m.Devices) {
					t.Fatal("settings lost")
				}
				if !step.ws {
					link := "kienzledoku://?kontextId=ctx&aktion=" + id + "&oAuthToken=abc&fhirBasisUrl=" + c.T2med.Target
					if e := dispatchWithBrowser(loaded, link, func(string) error { t.Fatal("opened browser"); return nil }); e == nil {
						t.Fatal("workstation activated")
					}
				}
			}
			if call("--disable", id) == nil || call("--enable", id, "unknown") == nil {
				t.Fatal("ambiguous request accepted")
			}
		})
	}
}

func TestRoleMigrationAndPlan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	legacy := `version=2
[t2med]
target="https://practice.invalid/aps/fhir/api/r4"
cdn_port=16570
[record]
mode="local"
enabled=true
[sms]
mode="local"
[ocr]
enabled=true
mode="local"
[ocr.settings]
retain="opaque"
[sumup]
mode="server"
enabled=true
url="https://practice.invalid:8446"
[befundwand]
mode="local"
enabled=true
adapter="/usr/local/bin/adapter"
[datenpflege]
mode="server"
enabled=true
url="https://practice.invalid:8444"
[datenpflege.settings]
workstation="station"
default_device="1"
[[datenpflege.settings.devices]]
number="1"
tablet="pad"
label="Raum 1"
`
	write := func(s string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(s), 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(legacy)
	c, e := loadConfig(path)
	if e != nil {
		t.Fatal(e)
	}
	for _, id := range []string{"ocr", "sumup", "befundwand", "datenpflege"} {
		m := c.Modules[id]
		if m.Service.Enabled != (id == "ocr") || m.Enabled != (id != "ocr") {
			t.Fatal("wrong legacy role", id)
		}
	}
	call := func(opt, request string) (string, error) {
		var out bytes.Buffer
		err := run(path, []string{opt}, strings.NewReader(request), &out)
		return out.String(), err
	}
	req := `{"changes":[{"module":"ocr","role":"workstation","enabled":true,"url":"https://127.0.0.1:8444"},{"module":"ocr","role":"service","enabled":true},{"module":"datenpflege","role":"service","enabled":true}]}`
	plan, e := call("--plan-roles", req)
	var result struct {
		Revision string
		Changes  []string
		Changed  bool
	}
	if e != nil || json.Unmarshal([]byte(plan), &result) != nil || result.Changed || len(result.Changes) == 0 {
		t.Fatal("plan", plan, e)
	}
	if raw, _ := os.ReadFile(path); string(raw) != legacy {
		t.Fatal("plan changed the file")
	}
	apply := fmt.Sprintf(`{"revision":%q,`, result.Revision) + req[1:]
	if _, err := call("--apply-roles", strings.Replace(apply, ":8444", ":8445", 1)); !errors.Is(err, errConflict) {
		t.Fatal("changed plan accepted")
	}
	write(legacy + "\n")
	if _, err := call("--apply-roles", apply); !errors.Is(err, errConflict) {
		t.Fatal("stale plan accepted")
	}
	write(legacy)
	if _, err := call("--apply-roles", apply); err != nil {
		t.Fatal(err)
	}
	c, e = loadConfig(path)
	if e != nil {
		t.Fatal(e)
	}
	if !c.Modules["ocr"].Service.Enabled || !c.Modules["ocr"].Enabled || c.Modules["ocr"].Settings["retain"] != "opaque" || !c.Modules["record"].Enabled || !c.Modules["datenpflege"].Service.Enabled || len(c.Modules["datenpflege"].Devices) != 1 {
		t.Fatal("roles or settings lost")
	}
	plan, e = call("--plan-roles", req)
	if e != nil || json.Unmarshal([]byte(plan), &result) != nil || len(result.Changes) > 0 {
		t.Fatal("not idempotent", plan, e)
	}
	for _, bad := range []string{
		`{"changes":[{"module":"record","role":"service","enabled":true}]}`,
		`{"changes":[{"module":"ocr","role":"service","enabled":true,"account":"bad account"}]}`,
		`{"changes":[{"module":"sumup","role":"service","enabled":true,"url":"https://self.invalid"}]}`,
		`{"changes":[{"module":"ocr","role":"service","enabled":true},{"module":"ocr","role":"service","enabled":false}]}`,
	} {
		if _, e := call("--plan-roles", bad); e == nil {
			t.Fatal("bad plan accepted")
		}
	}
	for _, bad := range []string{"[ocr.service]\nenabled=true", "[ocr.workstation]\nenabled=true", "[sms.service]\nenabled=true"} {
		write(legacy + bad + "\n")
		if _, err := loadConfig(path); err == nil {
			t.Fatal("mixed format accepted")
		}
	}
}

func TestServiceAccount(t *testing.T) {
	c := synthetic()
	m := moduleConfig{Service: &serviceRole{Enabled: true, Account: "kd-no-such-user-7064321"}, Mode: "server"}
	c.Modules["ocr"] = m
	h, _ := testSettings(t, c)
	if err := run(h.path, []string{"serve-ocr-stdio"}, strings.NewReader("{}\n"), io.Discard); err == nil {
		t.Fatal("unknown account admitted")
	}
	if runtime.GOOS == "linux" {
		current, e := user.Current()
		if e != nil {
			t.Fatal(e)
		}
		m.Service.Account = current.Username
		if !m.proxyAllowed("ocr", serviceRoleName) {
			t.Fatal("current user rejected")
		}
		if other, e := user.Lookup("nobody"); e == nil && other.Uid != current.Uid {
			m.Service.Account = other.Username
			if m.proxyAllowed("ocr", serviceRoleName) {
				t.Fatal("wrong UID admitted")
			}
		}
	}
}

func TestLocalAdapterCannotChangeSessionRole(t *testing.T) {
	c := synthetic()
	m := moduleConfig{Enabled: true, Mode: "local", Adapter: "/opt/desktop", Service: &serviceRole{Enabled: true, Account: "kd-no-such-user-7064321"}}
	c.Modules["befundwand"] = m
	cfg := proxyConfig{Target: c.T2med.Target}
	if c.checkProxy("befundwand", cfg) == nil {
		t.Fatal("unbound service session")
	}
	cfg.Role = workstationRole
	if err := c.checkProxy("befundwand", cfg); err != nil {
		t.Fatal(err)
	}
	m.Enabled = false
	m.Service.Account = ""
	c.Modules["befundwand"] = m
	if c.checkProxy("befundwand", cfg) == nil {
		t.Fatal("role changed during session")
	}
	m.Mode = "server"
	m.URL = "https://desk.invalid"
	m.Enabled = true
	m.Adapter = ""
	c.Modules["befundwand"] = m
	if c.checkProxy("befundwand", cfg) == nil {
		t.Fatal("HTTPS workstation authorized as a local adapter")
	}
	cfg.Role = serviceRoleName
	if err := c.checkProxy("befundwand", cfg); err != nil {
		t.Fatal(err)
	}
	m.Service.Enabled = false
	m.Mode = "local"
	m.Adapter = "/opt/desktop"
	m.URL = ""
	c.Modules["befundwand"] = m
	if c.checkProxy("befundwand", cfg) == nil {
		t.Fatal("disabled service acquired adapter rights")
	}
}
