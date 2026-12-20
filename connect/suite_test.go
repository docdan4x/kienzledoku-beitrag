package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSuiteRoles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	req := `{"t2med":{"target":"https://demo.invalid:16567/aps/fhir/api/r4"},"changes":[{"module":"record","role":"workstation","enabled":true},{"module":"sms","role":"workstation","enabled":true,"adapter":"/opt/kienzledoku-sms/kienzledoku-sms"},{"module":"ocr","role":"workstation","enabled":true,"mode":"server","url":"https://demo.invalid:8443"},{"module":"ocr","role":"service","enabled":true}]}`
	var out bytes.Buffer
	if err := suiteRoles(path, false, strings.NewReader(req), &out); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("plan wrote config")
	}
	var r struct {
		Revision string
		Changes  []string
	}
	json.Unmarshal(out.Bytes(), &r)
	edit := `{"revision":"` + r.Revision + `",` + req[1:]
	if err := suiteRoles(path, true, strings.NewReader(edit), &out); err != nil {
		t.Fatal(err)
	}
	if err := suiteRoles(path, true, strings.NewReader(edit), &out); err == nil {
		t.Fatal("stale revision accepted")
	}
	c, err := loadConfig(path)
	if err != nil || !c.Modules["ocr"].Service.Enabled || !c.Modules["ocr"].Enabled || !c.Modules["record"].Enabled || c.Modules["sms"].Adapter == "" {
		t.Fatal("missing role", err)
	}
	out.Reset()
	if err := suiteRoles(path, false, strings.NewReader(req), &out); err != nil {
		t.Fatal(err)
	}
	json.Unmarshal(out.Bytes(), &r)
	if len(r.Changes) > 0 {
		t.Fatal("non-idempotent", r.Changes)
	}
}
