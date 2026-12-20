package main

// Linux suite bootstrap and role edits use Connect's own typed TOML writer.
// A single revision covers the system file, requested roles and T2med settings.
import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
)

type suiteRequest struct {
	Revision string `json:"revision"`
	T2med    *struct {
		Target *string   `json:"target"`
		CA     *string   `json:"ca_file"`
		CDN    *int      `json:"cdn_port"`
		Launch *[]string `json:"launch_urls"`
	} `json:"t2med,omitempty"`
	ReviewedRevision *string      `json:"reviewed_revision,omitempty"`
	Pins             []suitePin   `json:"pins,omitempty"`
	Changes          []roleChange `json:"changes"`
}

func suiteRoles(path string, apply bool, input io.Reader, out io.Writer) error {
	var req suiteRequest
	b, e := io.ReadAll(io.LimitReader(input, 131073))
	if e != nil || len(b) > 131072 || !strictJSON(bytes.NewReader(b), &req) {
		return errors.New("Ungültige Suite-Einstellungen.")
	}
	s, e := readSnapshot(path)
	if e != nil {
		return e
	}
	before := s.Revision
	if req.ReviewedRevision != nil && *req.ReviewedRevision != before {
		return errConflict
	}
	supplied := req.Revision
	req.Revision = ""
	raw, _ := json.Marshal(req)
	rev := fmt.Sprintf("%x", sha256.Sum256(append([]byte(before), raw...)))
	if (apply || supplied != "") && supplied != rev {
		return errConflict
	}
	changes := []string{}
	if before == "" {
		changes = append(changes, "connect.init")
	}
	if req.connection(&s.Config) {
		changes = append(changes, "t2med")
	}
	if len(req.Pins) > 0 {
		changes = append(changes, "t2med.certificates")
	}
	seen := map[string]bool{}
	for _, a := range req.Changes {
		key := a.Module + "." + a.Role
		if seen[key] || a.Enabled == nil {
			return errors.New("Doppelte oder unvollständige Rolle.")
		}
		seen[key] = true
		old := s.Config.Modules[a.Module]
		m := old
		if a.Module == "record" || a.Module == "sms" {
			if a.Role != workstationRole || a.Account != nil || a.Mode != nil || a.URL != nil || a.CAFile != nil || a.Workstation != nil || a.Devices != nil || a.DefaultDevice != nil || a.Adapter != nil && a.Module != "sms" {
				return errLink
			}
			m.Enabled = *a.Enabled
			if a.Adapter != nil {
				m.Adapter = *a.Adapter
			}
		} else {
			m, e = a.apply(old)
			if e != nil {
				return e
			}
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
	if !apply && req.ReviewedRevision != nil && len(req.Pins) > 0 {
		if _, err := req.verifiedPins(s.Config); err != nil {
			return err
		}
	}
	if apply && len(changes) > 0 {
		if len(req.Pins) > 0 {
			pins, err := req.verifiedPins(s.Config)
			if err != nil {
				return err
			}
			s, e = updateConfig(path, before, s.Config, func(current map[string]certificatePin) error {
				for addr, pin := range pins {
					current[addr] = pin
				}
				return nil
			})
		} else {
			s, e = saveConfig(path, before, s.Config)
		}
		if e != nil {
			return e
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"revision": rev, "changed": before != s.Revision, "changes": changes})
}

func (req suiteRequest) connection(cfg *config) bool {
	if t := req.T2med; t != nil {
		prev := cfg.T2med
		if t.Target != nil {
			cfg.T2med.Target = *t.Target
		}
		if t.CA != nil {
			cfg.T2med.CAFile = *t.CA
		}
		if t.CDN != nil {
			cfg.T2med.CDNPort = *t.CDN
		}
		if t.Launch != nil {
			cfg.T2med.LaunchURLs = *t.Launch
		}
		if !reflect.DeepEqual(prev, cfg.T2med) {
			return true
		}
	}
	return false
}
