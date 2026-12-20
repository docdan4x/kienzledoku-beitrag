package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
)

// The central installer submits one patch for all selected roles. Omitted
// fields (including device mappings) and unrelated modules are never reset.
type roleChange struct {
	Module        string          `json:"module"`
	Role          string          `json:"role"`
	Enabled       *bool           `json:"enabled"`
	Account       *string         `json:"account,omitempty"`
	Mode          *string         `json:"mode,omitempty"`
	URL           *string         `json:"url,omitempty"`
	CAFile        *string         `json:"ca_file,omitempty"`
	Adapter       *string         `json:"adapter,omitempty"`
	Workstation   *string         `json:"workstation,omitempty"`
	DefaultDevice *string         `json:"default_device,omitempty"`
	DefaultTablet *string         `json:"default_tablet,omitempty"`
	Devices       *[]tabletDevice `json:"devices,omitempty"`
}

func (a roleChange) apply(m moduleConfig) (moduleConfig, error) {
	if a.Enabled == nil || !supportsService(a.Module) {
		return m, errors.New("Unvollständige oder unbekannte Modulrolle.")
	}
	m = m.roles(a.Module)
	m.forceRoles = m.legacyFlat
	if a.Role == serviceRoleName {
		if a.Mode != nil || a.URL != nil || a.CAFile != nil || a.Adapter != nil || a.Workstation != nil || a.DefaultDevice != nil || a.DefaultTablet != nil || a.Devices != nil {
			return m, errors.New("Arbeitsplatzangaben in der Dienstrolle.")
		}
		service := *m.Service
		service.Enabled = *a.Enabled
		if a.Account != nil {
			service.Account = *a.Account
		}
		m.Service = &service
	} else if a.Role == workstationRole && a.Account == nil {
		m.Enabled = *a.Enabled
		if a.Mode != nil {
			m.Mode = *a.Mode
		}
		if a.URL != nil {
			m.URL = *a.URL
		}
		if a.CAFile != nil {
			m.CAFile = *a.CAFile
		}
		if a.Adapter != nil {
			m.Adapter = *a.Adapter
		}
		if a.Workstation != nil {
			m.Workstation = *a.Workstation
		}
		if a.DefaultTablet != nil {
			if a.Module != "datenpflege" || a.DefaultDevice != nil {
				return m, errors.New("Nur ein Standardgerät für die Datenpflege angeben.")
			}
			m.DefaultTablet, m.DefaultDevice = *a.DefaultTablet, ""
		}
		if a.DefaultDevice != nil {
			m.DefaultDevice = *a.DefaultDevice
			m.DefaultTablet = ""
		}
		if a.Devices != nil {
			m.Devices = *a.Devices
		}
	} else {
		return m, errors.New("Ungültige Rollenzuordnung.")
	}
	return m, nil
}

func manageRoles(path, opt string, input io.Reader, out io.Writer) error {
	var request struct {
		Revision string       `json:"revision"`
		Changes  []roleChange `json:"changes"`
	}
	b, e := io.ReadAll(io.LimitReader(input, 131073))
	if e != nil || len(b) > 131072 || !strictJSON(bytes.NewReader(b), &request) || len(request.Changes) == 0 {
		return errors.New("Ungültiger Rollenplan.")
	}
	s, e := readSnapshot(path)
	if e != nil {
		return e
	}
	if s.Revision == "" {
		return errMissing
	}
	apply := opt == "--apply-roles"
	// A confirmation is specific to both the snapshot and the exact proposed changes.
	payload, err := json.Marshal(request.Changes)
	if err != nil {
		return errLink
	}
	revision := fmt.Sprintf("%x", sha256.Sum256(append([]byte(s.Revision), payload...)))
	if (apply || request.Revision != "") && request.Revision != revision {
		return errConflict
	}
	seen := map[string]bool{}
	changes := []string{}
	for _, a := range request.Changes {
		key := a.Module + "." + a.Role
		if seen[key] {
			return fmt.Errorf("Doppelte Rolle %s.", key)
		}
		seen[key] = true
		old := s.Config.Modules[a.Module]
		m, e := a.apply(old)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(old, m) {
			changes = append(changes, key)
		}
		s.Config.Modules[a.Module] = m
	}
	if e = s.Config.validate(); e != nil {
		return e
	}
	if m := s.Config.Modules["datenpflege"]; m.Enabled && m.Mode == "server" {
		if e = m.checkDevices(); e != nil {
			return e
		}
	}
	before := s.Revision
	if apply && len(changes) > 0 {
		s, e = saveConfig(path, before, s.Config)
		if e != nil {
			return e
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"revision": revision, "changed": before != s.Revision, "changes": changes})
}
