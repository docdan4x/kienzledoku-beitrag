package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
)

var errDeviceFormat = errors.New("Bisherige iPad-Zuordnung nicht kompatibel. Bitte Datenpflege prüfen und das iPad neu einrichten.")

type tabletDevice struct {
	Number string `toml:"number" json:"number"`
	Tablet string `toml:"tablet" json:"tablet"`
	Label  string `toml:"label,omitempty" json:"label,omitempty"`
}

func (m moduleConfig) hasDeviceSettings() bool {
	return m.Workstation != "" || m.DefaultDevice != "" || m.DefaultTablet != "" || len(m.Devices) != 0
}

// Older Connect processes re-read this file on every TLS connection and
// reject new top-level fields. Their module settings table is extensible.
func (m moduleConfig) withDeviceSettings() moduleConfig {
	if !m.hasDeviceSettings() {
		return m
	}
	s := make(map[string]any, len(m.Settings)+4)
	for k, v := range m.Settings {
		s[k] = v
	}
	if m.Workstation != "" {
		s["workstation"] = m.Workstation
	}
	if m.DefaultDevice != "" {
		s["default_device"] = m.DefaultDevice
	}
	if m.DefaultTablet != "" {
		s["default_tablet"] = m.DefaultTablet
	}
	if len(m.Devices) > 0 {
		s["devices"] = m.Devices
	}
	m.Workstation, m.DefaultDevice, m.DefaultTablet, m.Devices = "", "", "", nil
	m.Settings = s
	return m
}

func (m *moduleConfig) readDeviceSettings() error {
	values := map[string]any{}
	for _, k := range []string{"workstation", "default_device", "default_tablet", "devices"} {
		if v, ok := m.Settings[k]; ok {
			values[k] = v
			delete(m.Settings, k)
		}
	}
	if len(values) == 0 {
		return nil
	}
	if m.hasDeviceSettings() {
		return errors.New("Doppelte Datenpflege-Gerätezuordnung in der Konfiguration.")
	}
	data, err := json.Marshal(values)
	if err != nil || !strictJSON(bytes.NewReader(data), m) {
		return errors.New("Geräteeinstellungen für Datenpflege prüfen.")
	}
	return nil
}

var deviceNumber = regexp.MustCompile("^[1-9][0-9]{0,2}$")
var deviceName = regexp.MustCompile("^[a-z0-9-]{1,40}$")
var patientPath = regexp.MustCompile("^/Patient/[a-zA-Z0-9.-]{1,80}$")
var readPath = regexp.MustCompile(`^/(Encounter|Patient|DocumentReference)/[a-zA-Z0-9.-]{1,80}$`)
var recordPath = regexp.MustCompile(`^/Patient/[a-zA-Z0-9.-]{1,80}/\$eakte$`)

// Only old number-to-tablet aliases are local. A new default is the immutable
// tablet ID, never a number that the server might assign to another iPad.
func (m moduleConfig) checkDevices() error {
	numbers, tablets := map[string]bool{}, map[string]bool{}
	for _, d := range m.Devices {
		if !deviceNumber.MatchString(d.Number) || !deviceName.MatchString(d.Tablet) || invalidText(d.Label) || len([]rune(d.Label)) > 80 || numbers[d.Number] || tablets[d.Tablet] {
			return errors.New("Lokale iPad-Zuordnungen benötigen eindeutige Nummern (1–999) und Gerätekennungen.")
		}
		numbers[d.Number], tablets[d.Tablet] = true, true
	}
	if m.DefaultDevice != "" && (!numbers[m.DefaultDevice] || m.DefaultTablet != "") || m.DefaultTablet != "" && !deviceName.MatchString(m.DefaultTablet) {
		return errors.New("Lokales Standardgerät für die Datenpflege prüfen.")
	}
	if m.Workstation != "" && !deviceName.MatchString(m.Workstation) {
		return errors.New("Alte Arbeitsplatzkennung für die Datenpflege prüfen.")
	}
	return nil
}

func datenpflegeRequest(r *http.Request) bool {
	if len(r.Header.Values("Authorization")) != 1 || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return false
	}
	if r.Method == http.MethodGet {
		// The shared CDN handler checks the prefix, method and credential.
		if strings.HasPrefix(r.URL.Path, "/_cdn/cdn/") {
			return true
		}
		if readPath.MatchString(r.URL.Path) {
			return r.URL.RawQuery == ""
		}
		if !recordPath.MatchString(r.URL.Path) {
			return false
		}
		q := r.URL.Query()
		if q.Get("embedEncounter") != "true" {
			return false
		}
		return len(q) == 1 || len(q) == 3 && q.Get("start") != "" && q.Get("start") == q.Get("end")
	}
	if r.URL.RawQuery != "" {
		return false
	}
	switch r.Method {
	case http.MethodPut:
		return patientPath.MatchString(r.URL.Path) && r.Header.Get("If-Match") != ""
	case http.MethodPost:
		return r.URL.Path == "/Observation" || r.URL.Path == "/DocumentReference"
	}
	return false
}
