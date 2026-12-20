package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"time"
)

// No paths, executable names, shell commands or browser tokens cross the
// privilege boundary. Only an authenticated caller may commit the system file.
type commitRequest struct {
	Revision  string
	Document  []byte
	TrustEdit bool
}

const installedConnect = "/usr/local/bin/kienzleconnect"

var errAdminInput = errors.New("Ungültiger administrativer Speichervorgang.")
var errAdminDenied = errors.New("Speichern nicht bestätigt. Bitte erneut versuchen oder als Administrator mit sudo /usr/local/bin/kienzleconnect --settings-headless einrichten.")

func needsAdministrator(path string) bool {
	return runtime.GOOS == "linux" && path == systemPath() && os.Geteuid() != 0
}
func adminWriterAllowed(path string) bool {
	exe, err := os.Executable()
	return runtime.GOOS == "linux" && os.Geteuid() == 0 && err == nil && exe == installedConnect && path == systemPath() && trustedPaths(path)
}
func validateTrustChange(previous, next map[string]certificatePin, edit bool) error {
	added, removed := 0, 0
	for a, p := range previous {
		other, ok := next[a]
		if !ok {
			removed++
		} else if p.DER != other.DER || p.SHA256 != other.SHA256 || !p.ApprovedAt.Equal(other.ApprovedAt) {
			added++
		}
	}
	for a := range next {
		if _, ok := previous[a]; !ok {
			added++
		}
	}
	if !edit && (added != 0 || removed != 0) || added > 2 || removed > 1 || added > 0 && removed > 0 {
		return errAdminInput
	}
	return nil
}
func receiveCommit(path string, in io.Reader, out io.Writer) error {
	const limit = 2 << 20
	raw, err := io.ReadAll(io.LimitReader(in, limit+1))
	var req commitRequest
	if err != nil || len(raw) > limit || !strictJSON(bytes.NewReader(raw), &req) {
		return errAdminInput
	}
	_, err = commitDocument(path, req)
	switch {
	case errors.Is(err, errConflict):
		_, err = fmt.Fprintln(out, "conflict")
	case err == nil:
		_, err = fmt.Fprintln(out, "ok")
	default:
		return err
	}
	return err
}
func requestAdminSave(path string, req commitRequest) (snapshot, error) {
	var empty snapshot
	if !trustedPaths(path) {
		return empty, errors.New("Geschützte Connect-Installation und Konfigurationsordner prüfen.")
	}
	raw, err := json.Marshal(req)
	if err != nil {
		return empty, errAdminInput
	}
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/pkexec", "--disable-internal-agent", installedConnect, "--admin-save")
	cmd.Stdin = bytes.NewReader(raw)
	reply, err := cmd.Output()
	if err != nil {
		return empty, errAdminDenied
	}
	if string(reply) == "conflict\n" {
		return empty, errConflict
	}
	if string(reply) != "ok\n" {
		return empty, errAdminInput
	}
	result, err := readSnapshot(path)
	if err == nil && result.Revision != fmt.Sprintf("%x", sha256.Sum256(req.Document)) {
		return empty, errConflict
	}
	return result, err
}
