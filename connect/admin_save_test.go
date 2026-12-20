package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/pelletier/go-toml/v2"
)

func adminDocument(t *testing.T, cfg config, revision string, trust bool) []byte {
	t.Helper()
	document, err := toml.Marshal(cfg.disk())
	if err != nil {
		t.Fatal(err)
	}
	message, err := json.Marshal(commitRequest{Revision: revision, Document: document, TrustEdit: trust})
	if err != nil {
		t.Fatal(err)
	}
	return message
}

func TestAdminSaveRevisionAfterApproval(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	var result bytes.Buffer
	cfg := defaults()
	first := adminDocument(t, cfg, "", false)
	if err := receiveCommit(path, bytes.NewReader(first), &result); err != nil || result.String() != "ok\n" {
		t.Fatal(err, result.String())
	}
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0644 {
		t.Fatal("unexpected permissions", err)
	}
	snapshot, err := readSnapshot(path)
	if err != nil {
		t.Fatal(err)
	}
	cfg.T2med.CDNPort++
	planned := adminDocument(t, cfg, snapshot.Revision, false)
	cfg.T2med.CDNPort++
	if _, err = saveConfig(path, snapshot.Revision, cfg); err != nil {
		t.Fatal(err)
	}
	result.Reset()
	if err = receiveCommit(path, bytes.NewReader(planned), &result); err != nil || result.String() != "conflict\n" {
		t.Fatal("stale config", err)
	}
	current, err := readSnapshot(path)
	if err != nil || current.Config.T2med.CDNPort != cfg.T2med.CDNPort {
		t.Fatal("overwritten", err)
	}
}

func TestAdminSaveLimits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	var result bytes.Buffer
	for _, data := range [][]byte{[]byte("{\"Document\":\"Ww==\"}"), []byte("{\"Path\":\"/tmp/elsewhere\"}"), make([]byte, 2<<20+1)} {
		if err := receiveCommit(path, bytes.NewReader(data), &result); err == nil {
			t.Fatal("invalid request accepted")
		}
	}
	for _, args := range [][]string{{"--admin-save"}, {"--admin-save", path}} {
		if err := run(path, args, bytes.NewReader(adminDocument(t, defaults(), "", false)), &result); err == nil {
			t.Fatal("privileged entrypoint accepted alternate path")
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("unexpected write")
	}
}

func TestAdminSavePins(t *testing.T) {
	path := filepath.Join(t.TempDir(), "kienzledoku.toml")
	var out bytes.Buffer
	cfg := defaults()
	cfg.pins = map[string]certificatePin{"praxis.invalid:16567": testPin(newLeaf(t))}
	send := func(rev string, trust bool) error {
		out.Reset()
		return receiveCommit(path, bytes.NewReader(adminDocument(t, cfg, rev, trust)), &out)
	}
	if send("", false) == nil {
		t.Fatal("config cannot silently add pins")
	}
	if err := send("", true); err != nil {
		t.Fatal(err)
	}
	stored, err := readSnapshot(path)
	if err != nil || len(stored.Certificates) != 1 {
		t.Fatal("missing certificate", err)
	}
	cfg.pins = nil
	if send(stored.Revision, false) == nil {
		t.Fatal("config cannot silently drop pins")
	}
	if err = send(stored.Revision, true); err != nil || out.String() != "ok\n" {
		t.Fatal("revocation", err)
	}
}
