package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/user"
	"regexp"
	"runtime"
	"strconv"

	"github.com/pelletier/go-toml/v2"
)

const (
	workstationRole = "workstation"
	serviceRoleName = "service"
)

type serviceRole struct {
	Enabled bool   `toml:"enabled" json:"enabled"`
	Account string `toml:"account,omitempty" json:"account"`
}

type diskRoles struct {
	Workstation *moduleConfig  `toml:"workstation"`
	Service     *serviceRole   `toml:"service"`
	Settings    map[string]any `toml:"settings,omitempty"`
}

func supportsService(id string) bool {
	switch id {
	case "ocr", "sumup", "befundwand", "datenpflege":
		return true
	}
	return false
}

func (m moduleConfig) roles(id string) moduleConfig {
	if !supportsService(id) || m.Service != nil {
		return m
	}
	m.Service = &serviceRole{}
	// An existing desktop adapter is itself the local consumer of serve-*-stdio.
	if m.Mode == "local" && (m.Adapter == "" || id == "sumup" || id == "datenpflege") {
		m.legacyService = true
		m.Service.Enabled = m.Enabled
		m.Enabled = false
		m.Mode = "server"
	}
	return m
}

// Keep schema 2 readable for existing single-role installations until the role
// layout actually changes. An explicit two-table configuration never collapses.
func (m moduleConfig) diskRoles() any {
	if m.Service == nil {
		return m
	}
	if m.legacyFlat && !m.forceRoles && m.Service.Account == "" {
		if m.legacyService && !m.Enabled && m.Mode == "server" && m.URL == "" && m.CAFile == "" {
			m.Enabled = m.Service.Enabled
			m.Mode = "local"
			return m
		}
		if !m.legacyService && !m.Service.Enabled {
			return m
		}
	}
	roles := diskRoles{Service: m.Service, Settings: m.Settings}
	m.Service = nil
	m.Settings = nil
	roles.Workstation = &m
	return roles
}

func decodeRoles(id string, raw any) (moduleConfig, error) {
	var m moduleConfig
	fields, ok := raw.(map[string]any)
	if !ok {
		return m, errors.New("Modulabschnitt fehlt.")
	}
	// Earlier Datenpflege configurations can have a string named workstation.
	_, table := fields["workstation"].(map[string]any)
	_, service := fields["service"]
	b, err := toml.Marshal(fields)
	if err != nil {
		return m, errors.New("Ungültige Einstellungen.")
	}
	decoder := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields()
	if !table && !service {
		if decoder.Decode(&m) != nil || (m.Mode == "local" && (m.URL != "" || m.CAFile != "" || m.hasDeviceSettings())) {
			if id == "datenpflege" {
				return m, errDeviceFormat
			}
			return m, errors.New("Ungültige bisherige Einstellungen.")
		}
		m.legacyFlat = true
		return m.roles(id), nil
	}
	var d diskRoles
	if decoder.Decode(&d) != nil || (d.Workstation != nil && d.Workstation.Settings != nil) {
		if id == "datenpflege" {
			return m, errDeviceFormat
		}
		return m, errors.New("Alte und neue Rolleneinträge dürfen nicht gemischt werden.")
	}
	if d.Workstation != nil {
		m = *d.Workstation
	}
	if !m.Enabled && m.Mode == "" {
		m.Mode = "server"
	}
	m.Service = d.Service
	if m.Service == nil {
		m.Service = &serviceRole{}
	}
	m.Settings = d.Settings
	return m, nil
}

var accountName = regexp.MustCompile(`^[a-zA-Z_][a-zA-Z0-9_.-]{0,62}[$]?$`)

func (m moduleConfig) validateRoles(id string) error {
	if m.Service == nil {
		return nil
	}
	if !supportsService(id) {
		return fmt.Errorf("Für %s gibt es keine Dienstrolle.", id)
	}
	if name := m.Service.Account; name != "" && !accountName.MatchString(name) {
		return fmt.Errorf("Ungültiges Dienstkonto für %s.", id)
	}
	if m.Mode == "local" && (id == "sumup" || id == "datenpflege" || m.Enabled && m.Adapter == "") {
		return fmt.Errorf("Für %s am Arbeitsplatz einen Server oder einen verfügbaren lokalen Starter wählen.", id)
	}
	return nil
}

func (s serviceRole) checkAccount(enforce bool) error {
	if s.Account == "" {
		return nil
	}
	if runtime.GOOS != "linux" {
		return errors.New("Das gebundene Dienstkonto erfordert Linux.")
	}
	u, e := user.Lookup(s.Account)
	if e != nil {
		return errors.New("Das konfigurierte Dienstkonto fehlt auf diesem Rechner.")
	}
	if enforce && u.Uid != strconv.Itoa(os.Geteuid()) {
		return errors.New("Das ausführende Konto ist nicht das freigegebene Dienstkonto.")
	}
	return nil
}

func (m moduleConfig) proxyRole(id string) string {
	m = m.roles(id)
	if m.Service != nil && m.Service.Enabled {
		return serviceRoleName
	}
	return workstationRole
}

func (m moduleConfig) proxyAllowed(id, role string) bool {
	m = m.roles(id)
	if role == "" {
		role = m.proxyRole(id)
	}
	switch role {
	case serviceRoleName:
		return m.Service != nil && m.Service.Enabled && m.Service.checkAccount(true) == nil
	case workstationRole:
		return m.Enabled && m.Mode == "local" && (!supportsService(id) || m.Adapter != "")
	}
	return false
}

func (m moduleConfig) checkRole(id, role string) error {
	m = m.roles(id)
	switch role {
	case serviceRoleName:
		if m.Service == nil || !m.Service.Enabled {
			return fmt.Errorf("Für %s ist der Dienst nicht freigegeben.", id)
		}
	case workstationRole:
		if !m.Enabled {
			return fmt.Errorf("Für %s ist der Arbeitsplatz deaktiviert.", id)
		}
	default:
		return errors.New("Rolle workstation oder service angeben.")
	}
	return nil
}

func testService(id string, c config, enforce bool) (string, error) {
	m := c.Modules[id].roles(id)
	if e := m.checkRole(id, serviceRoleName); e != nil {
		return "", e
	}
	if e := m.Service.checkAccount(enforce); e != nil {
		return "", e
	}
	if _, e := rootsFor(c.T2med.CAFile); e != nil {
		return "", e
	}
	return "Dienstrolle eingerichtet. Der Dienst startet Connect über serve-" + id + "-stdio.", nil
}
