package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"
)

type commitRequest struct {
	Revision  string
	Document  []byte
	TrustEdit bool
}

var errAdminInput = errors.New("Ungültiger administrativer Speichervorgang.")
var errAdminDenied = errors.New("macOS hat das Speichern nicht bestätigt. Bitte erneut versuchen oder den Installationsordner prüfen.")

func needsAdministrator(path string) bool {
	// The installer already checks write access to /Applications and the
	// system folder. It uses the same revision-locked writer as root.
	if runtime.GOOS != "darwin" || path != systemPath() || os.Geteuid() == 0 {
		return false
	}
	return !(len(os.Args) == 2 && os.Args[1] == "--suite-apply")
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

// The elevated shell has a single fixed destination. No executable from
// Applications or the DMG runs as root. No TOML content becomes shell text.
const macCommit = `set -eu
umask 077
export PATH=/usr/bin:/bin
test ! -L "$dir"
cd "$dir"
test ! -L kienzledoku.toml
if ! (set -C; : > kienzledoku.toml.lock) 2>/dev/null; then echo conflict; exit 0; fi
tmp=''
trap 'if test -n "$tmp"; then /bin/rm -f "$tmp"; fi; /bin/rm -f kienzledoku.toml.lock' EXIT
hash() { /usr/bin/shasum -a 256 < "$1" | /usr/bin/cut -d ' ' -f1; }
rev=''
if test -e kienzledoku.toml; then
    test -f kienzledoku.toml
    rev=$(hash kienzledoku.toml)
    test -n "$rev"
fi
if test "$rev" != "$before"; then echo conflict; exit 0; fi
test -f "$src" && test ! -L "$src" || exit 1
tmp=$(/usr/bin/mktemp .connect-XXXXXXXX)
# Read only the proposed bytes, then check their digest before publication.
/bin/dd if="$src" of="$tmp" bs=1048576 count=1 2>/dev/null
test "$(hash "$tmp")" = "$after"
/bin/chmod 0644 "$tmp"
/bin/mv -f "$tmp" kienzledoku.toml
tmp=''
echo ok`

func requestAdminSave(path string, req commitRequest) (snapshot, error) {
	var empty snapshot
	const dir = "/Library/Application Support/KienzleDoku"
	if runtime.GOOS != "darwin" || path != dir+"/kienzledoku.toml" || len(req.Document) > 1024*1024 {
		return empty, errAdminInput
	}
	old, err := readSnapshot(path)
	if err != nil {
		return empty, err
	}
	if old.Revision != req.Revision {
		return empty, errConflict
	}
	next, err := decodeSnapshot(path, req.Document)
	if err != nil {
		return empty, err
	}
	if err = validateTrustChange(old.Config.pins, next.Config.pins, req.TrustEdit); err != nil {
		return empty, err
	}
	f, err := os.CreateTemp("/private/tmp", "kd-connect-")
	if err != nil {
		return empty, errAdminDenied
	}
	defer os.Remove(f.Name())
	_, err = f.Write(req.Document)
	if closeErr := f.Close(); err != nil || closeErr != nil {
		return empty, errAdminDenied
	}
	// Only local constants, generated decimal digits and SHA-256 hex strings.
	shell := fmt.Sprintf("dir='%s'\nsrc='%s'\nbefore='%s'\nafter='%x'\n", dir, f.Name(), old.Revision, sha256.Sum256(req.Document)) + macCommit
	ctx, cancel := context.WithTimeout(context.Background(), 110*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/usr/bin/osascript", "-")
	cmd.Stdin = strings.NewReader("do shell script " + strconv.Quote(shell) + " with administrator privileges with prompt \"KienzleDoku Connect möchte die geprüften Systemeinstellungen speichern.\"")
	out, err := cmd.Output()
	if err != nil {
		return empty, errAdminDenied
	}
	if string(out) == "conflict\n" {
		return empty, errConflict
	}
	if string(out) != "ok\n" {
		return empty, errAdminInput
	}
	result, err := readSnapshot(path)
	if err == nil && result.Revision != next.Revision {
		return empty, errConflict
	}
	return result, err
}
