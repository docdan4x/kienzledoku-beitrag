package main

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"testing"
)

func TestLinuxInstallerCompleteRolePlan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	edit := func(changes []map[string]any) {
		input := map[string]any{"changes": changes}
		for _, arg := range []string{"--suite-plan", "--suite-apply"} {
			b, _ := json.Marshal(input)
			out := new(bytes.Buffer)
			if e := run(path, []string{arg}, bytes.NewReader(b), out); e != nil {
				t.Fatal(arg, e)
			}
			var r struct{ Revision string }
			if json.Unmarshal(out.Bytes(), &r) != nil || r.Revision == "" {
				t.Fatal("missing revision")
			}
			input["revision"] = r.Revision
		}
	}
	var changes []map[string]any
	ids := []string{"ocr", "befundwand", "sumup", "datenpflege"}
	for _, id := range ids {
		w := map[string]any{"role": "workstation", "module": id, "enabled": true, "mode": "server", "url": "https://10.1.1.3:8445", "adapter": ""}
		if id == "datenpflege" {
			w["workstation"] = "empfang-1"
			w["devices"] = []tabletDevice{{Number: "1", Tablet: "ipad-1", Label: "Links"}}
			w["default_device"] = "1"
		}
		changes = append(changes, w, map[string]any{"module": id, "role": "service", "enabled": true, "account": "kd-test"})
	}
	edit(changes)
	for _, id := range ids {
		for _, role := range []string{"service", "workstation"} {
			if e := run(path, []string{"--check-role", id, role}, nil, nil); e != nil {
				t.Fatal(id, role, e)
			}
		}
		edit([]map[string]any{{"module": id, "role": "service", "enabled": false}})
		if e := run(path, []string{"--check-role", id, "workstation"}, nil, nil); e != nil {
			t.Fatal("lost workstation", id)
		}
		if e := run(path, []string{"--check-role", id, "service"}, nil, nil); e == nil {
			t.Fatal("service not disabled", id)
		}
	}
	s, e := readSnapshot(path)
	if e != nil || len(s.Config.Modules["datenpflege"].Devices) != 1 {
		t.Fatal("lost tablet mapping", e)
	}
}

func TestLinuxSuiteDatenpflege11(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	edit := func(change map[string]any) {
		change["module"] = "datenpflege"
		change["enabled"] = true
		request := map[string]any{"changes": []map[string]any{change}}
		for _, cmd := range []string{"--suite-plan", "--suite-apply"} {
			data, _ := json.Marshal(request)
			buf := new(bytes.Buffer)
			if err := run(path, []string{cmd}, bytes.NewReader(data), buf); err != nil {
				t.Fatal(cmd, err)
			}
			var result struct{ Revision string }
			if json.Unmarshal(buf.Bytes(), &result) != nil || result.Revision == "" {
				t.Fatal("missing revision")
			}
			request["revision"] = result.Revision
		}
	}
	edit(map[string]any{"role": "workstation", "url": "https://praxis.invalid:8444", "mode": "server"})
	edit(map[string]any{"role": "workstation", "devices": []tabletDevice{{Number: "2", Tablet: "tablet-2"}}, "default_tablet": "tablet-2"})
	edit(map[string]any{"role": "service"})
	edit(map[string]any{"role": "workstation", "url": "https://10.1.1.3:8444"})
	s, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	d := s.Config.Modules["datenpflege"]
	if d.DefaultTablet != "tablet-2" || len(d.Devices) != 1 || d.Devices[0].Number != "2" || d.Service == nil || !d.Service.Enabled || d.Workstation != "" {
		t.Fatal("local device settings or service role lost")
	}
}
