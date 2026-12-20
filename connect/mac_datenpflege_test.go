package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strings"
	"testing"
)

func TestMacDatenpflegeRolesPreservePins(t *testing.T) {
	_, cfg := dpFixture(t, func(string, map[string]any, http.ResponseWriter) { t.Error("unexpected request") })
	m := cfg.Modules["datenpflege"]
	m.DefaultTablet = "pad-a"
	m.Devices = []tabletDevice{{Number: "9", Tablet: "pad-a", Label: "Empfang"}}
	cfg.Modules["datenpflege"] = m
	h, s := testSettings(t, cfg)
	a, reports := reviewed(t, h, s, "datenpflege")
	a.Approvals = []approval{{"datenpflege", reports[0].Review}}
	saved, err := h.approve(context.Background(), a)
	if err != nil || len(saved.Config.pins) != 1 {
		t.Fatal("pin", err)
	}
	for _, role := range []string{"service", "workstation"} {
		for _, enabled := range []bool{false, true} {
			request := map[string]any{"changes": []map[string]any{{"module": "datenpflege", "role": role, "enabled": enabled}}}
			for _, cmd := range []string{"--suite-plan", "--suite-apply"} {
				b, _ := json.Marshal(request)
				var out bytes.Buffer
				if err := run(h.path, []string{cmd}, bytes.NewReader(b), &out); err != nil {
					t.Fatal(err)
				}
				var response struct{ Revision string }
				if json.Unmarshal(out.Bytes(), &response) != nil || response.Revision == "" {
					t.Fatal(cmd)
				}
				request["revision"] = response.Revision
			}
			now, err := readSnapshot(h.path)
			if err != nil || !reflect.DeepEqual(now.Config.pins, saved.Config.pins) {
				t.Fatal("lost trust", err)
			}
			dp := now.Config.Modules["datenpflege"]
			if dp.DefaultTablet != m.DefaultTablet || !reflect.DeepEqual(dp.Devices, m.Devices) || dp.URL != m.URL {
				t.Fatal("lost local setting")
			}
		}
	}
}

func TestMacManagementDenial(t *testing.T) {
	for _, body := range []string{"<html>SENSITIVE</html>", `{"ok":false,"code":"AUTH","message":"SENSITIVE"}`} {
		srv, c := dpFixture(t, func(_ string, _ map[string]any, w http.ResponseWriter) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte(body))
		})
		d, err := newDPClient(c)
		if err != nil {
			t.Fatal(err)
		}
		for _, path := range []string{"/devices.php", "/pairing.php", "/launch.php"} {
			before := srv.calls.Load()
			_, err = d.post(context.Background(), path, map[string]any{"action": "status"})
			if err == nil || strings.Contains(err.Error(), "SENSITIVE") || srv.calls.Load() != before+1 {
				t.Fatal("unexpected response or retry", path, err)
			}
			if strings.Contains(err.Error(), "Falls der Server den Zugriff beschränkt") != (path != "/launch.php") {
				t.Error("wrong IP hint", path, err)
			}
		}
	}
}
