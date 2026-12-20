package main

import (
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDeviceMappingAndRoute(t *testing.T) {
	c := synthetic()
	base := "kienzledoku://?kontextId=ctx&fhirBasisUrl=" + url.QueryEscape(c.T2med.Target) + "&oAuthToken=token"
	for _, extra := range []string{"&geraet=1", "&aktion=sms&geraet=1", "&aktion=datenpflege&geraet=1&geraet=2", "&aktion=datenpflege&geraet=01", "&aktion=datenpflege&geraet=0", "&aktion=datenpflege&geraet=ipad", "&aktion=datenpflege&geraet=1000"} {
		if _, err := parseActivation(base+extra, c.T2med); err == nil {
			t.Errorf("accepted %s", extra)
		}
	}
	m := moduleConfig{Mode: "server", Enabled: true, URL: "https://practice.invalid", Workstation: "desk", DefaultDevice: "1", Devices: []tabletDevice{{"1", "ipad", "Raum 1"}}}
	for _, d := range []tabletDevice{{"1", "other", ""}, {"2", "ipad", ""}, {"2", "../other", ""}, {"3", "other", "\n"}} {
		m.Devices = append(m.Devices[:1], d)
		if m.checkDevices() == nil {
			t.Errorf("accepted %#v", d)
		}
	}
	m.Devices = m.Devices[:1]
	m.DefaultDevice = "3"
	if m.checkDevices() == nil {
		t.Error("accepted missing default")
	}
}

func TestDatenpflegeSharedSettings(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	c := synthetic()
	c.Modules["datenpflege"] = moduleConfig{Mode: "server", Enabled: true, URL: "https://practice.invalid", Workstation: "desk", DefaultDevice: "1", Devices: []tabletDevice{{"1", "ipad", "Raum 1"}}}
	s, err := saveConfig(path, "", c)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(raw), "[datenpflege.settings]") || strings.Contains(string(raw), "[[datenpflege.devices]]") {
		t.Fatal("not compatible with 2.0.2")
	}
	m := s.Config.Modules["datenpflege"]
	if m.Workstation != "desk" || len(m.Devices) != 1 || m.Devices[0].Label != "Raum 1" {
		t.Fatal("device not restored")
	}
	s.Config.Modules["datenpflege"] = moduleConfig{Enabled: true, Mode: "local"}
	s, err = saveConfig(path, s.Revision, s.Config)
	if err != nil || len(s.Config.Modules["datenpflege"].Devices) != 0 {
		t.Fatal("stale device settings", err)
	}
}

func TestDatenpflegeWriteLimits(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		allow        bool
	}{
		{"GET", "/Patient/1", true}, {"GET", "/Patient/1/$eakte?embedEncounter=true", true}, {"GET", "/Patient", false}, {"GET", "/Practitioner/1", false},
		{"POST", "/Encounter", false}, {"DELETE", "/Patient/1", false}, {"PUT", "/Patient/1", false},
		{"POST", "/Observation", true}, {"POST", "/DocumentReference", true}, {"PATCH", "/Patient/1", false},
	} {
		r := httptest.NewRequest(tc.method, tc.path, nil)
		r.Header.Set("Authorization", "Bearer test")
		if datenpflegeRequest(r) != tc.allow {
			t.Error(tc)
		}
	}
}
