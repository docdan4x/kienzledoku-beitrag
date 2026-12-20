package main

import (
	"crypto/sha256"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// Exercise the exact elevated transaction without elevation or real settings.
func TestMacAdminTransaction(t *testing.T) {
	dir := t.TempDir()
	stage := filepath.Join(dir, "input")
	dest := filepath.Join(dir, "kienzledoku.toml")
	first := []byte("example = 'first'\n")
	second := []byte("example = 'second'\n")
	digest := func(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
	apply := func(before, after string) (string, error) {
		c := exec.Command("/bin/sh", "-c", macCommit)
		c.Env = []string{"dir=" + dir, "src=" + stage, "before=" + before, "after=" + after}
		b, e := c.CombinedOutput()
		return string(b), e
	}
	if err := os.WriteFile(stage, first, 0600); err != nil {
		t.Fatal(err)
	}
	if got, e := apply("", digest(first)); e != nil || got != "ok\n" {
		t.Fatal(e, got)
	}
	if err := os.WriteFile(stage, second, 0600); err != nil {
		t.Fatal(err)
	}
	if got, e := apply("", digest(second)); e != nil || got != "conflict\n" {
		t.Fatal(e, got)
	}
	if _, e := apply(digest(first), digest(first)); e == nil {
		t.Fatal("modified input accepted")
	}
	if current, e := os.ReadFile(dest); e != nil || string(current) != string(first) {
		t.Fatal("original lost", e)
	}
	if got, e := apply(digest(first), digest(second)); e != nil || got != "ok\n" {
		t.Fatal(e, got)
	}
	if info, e := os.Stat(dest); e != nil || info.Mode().Perm() != 0644 {
		t.Fatal("unexpected permissions")
	}
}
