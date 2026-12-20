package main

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/pelletier/go-toml/v2"
	"io"
	"os"
)

// Only expose the connection fields needed by the local installer.
// Tokens, pins, private settings and patient data never enter its web view.
func suiteInfo(path string, out io.Writer) error {
	s, err := readSnapshot(path)
	if err != nil {
		return err
	}
	var old struct {
		Connection struct {
			Mode   string `toml:"mode" json:"mode"`
			Target string `toml:"target" json:"target"`
			CA     string `toml:"ca_file" json:"ca_file"`
		} `toml:"connection" json:"connection"`
		Commander struct {
			URL string `toml:"url" json:"url"`
		} `toml:"commander" json:"commander"`
	}
	profile := ""
	if file, e := legacyPath(); e == nil {
		if data, e := os.ReadFile(file); e == nil {
			profile = fmt.Sprintf("%x", sha256.Sum256(data))
			if toml.Unmarshal(data, &old) != nil {
				profile = "invalid"
			}
		} else if !os.IsNotExist(e) {
			profile = "invalid"
		}
	}
	return json.NewEncoder(out).Encode(map[string]any{"revision": s.Revision, "config": s.Config, "record": old, "profile": profile})
}
