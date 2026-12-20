package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"testing"
	"time"
)

func TestSuiteCertificateRoundTrip(t *testing.T) {
	for _, variant := range []string{"same", "different", "changed", "expired", "stale", "wrong-address", "wrong-pin", "duplicate"} {
		t.Run(variant, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "kienzledoku.toml")
			cert := newLeaf(t)
			if variant == "expired" {
				cert = testLeaf(t, "praxis.invalid", time.Now().Add(-2*time.Hour), time.Now().Add(-time.Hour))
			}
			fhir := newFixture(t, cert, nil)
			if variant == "different" {
				cert = newLeaf(t)
			}
			cdn := newFixture(t, cert, nil)
			input := map[string]any{"t2med": map[string]any{"target": fmt.Sprintf("https://127.0.0.1:%d/aps/fhir/api/r4", fhir.port()), "cdn_port": cdn.port()}}
			call := func(cmd string, dst any) error {
				raw, _ := json.Marshal(input)
				var out bytes.Buffer
				if err := run(path, []string{cmd}, bytes.NewReader(raw), &out); err != nil {
					return err
				}
				return json.Unmarshal(out.Bytes(), dst)
			}
			var preview struct {
				Reports  []certificateReport
				Reviewed int64
			}
			if err := call("--suite-certificates", &preview); err != nil || len(preview.Reports) != 2 {
				t.Fatal(err)
			}
			var pins []suitePin
			for _, r := range preview.Reports {
				pins = append(pins, suitePin{r.Module, r.Address, r.SHA256, r.Previous, preview.Reviewed})
			}
			switch variant {
			case "changed":
				rotated := newLeaf(t)
				cdn.leaf.Store(&rotated)
			case "stale":
				pins[1].Reviewed -= 301
			case "wrong-address":
				pins[1].Address = "other:123"
			case "wrong-pin":
				pins[0].SHA256 = "incorrect"
			case "duplicate":
				pins[1] = pins[0]
			}
			input["pins"] = pins
			var result struct{ Revision string }
			if err := call("--suite-plan", &result); err != nil {
				t.Fatal(err)
			}
			input["revision"] = result.Revision
			err := call("--suite-apply", &result)
			snap, readErr := readSnapshot(path)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if variant == "same" || variant == "different" {
				if err != nil || len(snap.Certificates) != 2 {
					t.Fatal("pins missing", err)
				}
				delete(input, "revision")
				delete(input, "pins")
				if err = call("--suite-certificates", &preview); err != nil {
					t.Fatal(err)
				}
				for _, r := range preview.Reports {
					if !r.Allowed || r.CanPin || r.Previous != r.SHA256 {
						t.Fatal("stored pin not reused")
					}
				}
			} else if err == nil || snap.Revision != "" {
				t.Fatal("stale or invalid review committed")
			}
			if fhir.calls.Load()+cdn.calls.Load() != 0 {
				t.Fatal("unexpected application request")
			}
		})
	}
}

func TestWindowsSuiteRejectsStalePreviewEvenWithoutPin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	request := []byte(`{"changes":[],"reviewed_revision":""}`)
	var out bytes.Buffer
	if err := run(path, []string{"--suite-plan"}, bytes.NewReader(request), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := saveConfig(path, "", defaults()); err != nil {
		t.Fatal(err)
	}
	if err := run(path, []string{"--suite-plan"}, bytes.NewReader(request), &out); err != errConflict {
		t.Fatal("obsolete review accepted", err)
	}
}
