package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"

	"github.com/pelletier/go-toml/v2"
)

const version = "2.2.0"

var moduleIDs = []string{"record", "ocr", "sumup", "befundwand", "sms", "datenpflege"}
var errConflict = errors.New("Die Konfiguration wurde inzwischen geändert. Bitte neu laden.")
var errMissing = errors.New("Connect ist noch nicht eingerichtet. Einstellungen öffnen oder --init verwenden.")

type t2medConfig struct {
	Target           string   `toml:"target" json:"target"`
	CAFile           string   `toml:"ca_file" json:"ca_file"`
	AllowInsecureTLS bool     `toml:"allow_insecure_tls,omitempty" json:"-"` // 2.0.1 input only, never a TLS policy
	CDNPort          int      `toml:"cdn_port" json:"cdn_port"`
	LaunchURLs       []string `toml:"launch_urls" json:"launch_urls"`
}

type moduleConfig struct {
	// The existing fields describe the workstation. Services never inherit its URL or CA.
	Service                    *serviceRole `toml:"-" json:"service,omitempty"`
	legacyService              bool
	legacyFlat, forceRoles     bool
	Enabled                    bool           `toml:"enabled" json:"enabled"`
	Mode                       string         `toml:"mode" json:"mode"`
	URL                        string         `toml:"url" json:"url"`
	CAFile                     string         `toml:"ca_file" json:"ca_file"`
	Adapter                    string         `toml:"adapter" json:"adapter"`
	Workstation                string         `toml:"workstation,omitempty" json:"workstation,omitempty"`
	Devices                    []tabletDevice `toml:"devices,omitempty" json:"devices,omitempty"`
	DefaultDevice              string         `toml:"default_device,omitempty" json:"default_device,omitempty"`
	DefaultTablet              string         `toml:"default_tablet,omitempty" json:"default_tablet,omitempty"`
	configPath, configRevision string
	// Each module owns this subtree. Never send it to the browser or a launcher.
	Settings map[string]any `toml:"settings,omitempty" json:"-"`
}

type config struct {
	pins    map[string]certificatePin
	T2med   t2medConfig             `json:"t2med"`
	Modules map[string]moduleConfig `json:"modules"`
}
type diskConfig struct {
	Pins        map[string]certificatePin `toml:"certificates,omitempty"`
	Version     int                       `toml:"version"`
	T2med       t2medConfig               `toml:"t2med"`
	Record      moduleConfig              `toml:"record"`
	OCR         any                       `toml:"ocr"`
	SumUp       any                       `toml:"sumup"`
	Befundwand  any                       `toml:"befundwand"`
	SMS         moduleConfig              `toml:"sms"`
	Datenpflege any                       `toml:"datenpflege"`
}

func (c config) disk() diskConfig {
	m := c.Modules
	t := c.T2med
	t.AllowInsecureTLS = false
	return diskConfig{c.pins, 2, t, m["record"], m["ocr"].diskRoles(), m["sumup"].diskRoles(), m["befundwand"].diskRoles(), m["sms"], m["datenpflege"].withDeviceSettings().diskRoles()}
}
func (d diskConfig) config() (config, error) {
	c := config{d.Pins, d.T2med, map[string]moduleConfig{"record": d.Record, "sms": d.SMS}}
	for id, raw := range map[string]any{"ocr": d.OCR, "sumup": d.SumUp, "befundwand": d.Befundwand, "datenpflege": d.Datenpflege} {
		m, err := decodeRoles(id, raw)
		if err != nil {
			return config{}, fmt.Errorf("Rollen für %s prüfen. %w", id, err)
		}
		c.Modules[id] = m
	}
	return c, nil
}

func systemPath() string {
	dir := "/etc/kienzledoku"
	switch runtime.GOOS {
	case "darwin":
		dir = "/Library/Application Support/KienzleDoku"
	case "windows":
		base := os.Getenv("ProgramData")
		if !filepath.IsAbs(base) {
			base = `C:\ProgramData`
		}
		dir = filepath.Join(base, "KienzleDoku")
	}
	return filepath.Join(dir, "kienzledoku.toml")
}

func defaults() config {
	c := config{nil, t2medConfig{Target: "https://127.0.0.1:16567/aps/fhir/api/r4", CDNPort: 16570, LaunchURLs: []string{}}, map[string]moduleConfig{}}
	for _, id := range moduleIDs {
		mode := "server"
		if id == "record" || id == "sms" {
			mode = "local"
		}
		c.Modules[id] = moduleConfig{Mode: mode}.roles(id)
	}
	return c
}

func legacyPath() (string, error) {
	dir := os.Getenv("KIENZLEDOKU_CONFIG_DIR")
	if dir == "" {
		if runtime.GOOS == "windows" {
			dir = filepath.Join(os.Getenv("LOCALAPPDATA"), "kienzledoku record")
		} else {
			base, err := os.UserConfigDir()
			if err != nil {
				return "", err
			}
			name := "kienzledoku"
			if runtime.GOOS == "darwin" {
				name = "Kienzledoku"
			}
			dir = filepath.Join(base, name)
		}
	}
	if !filepath.IsAbs(dir) {
		return "", errors.New("Record-Konfigurationspfad ist ungültig.")
	}
	return filepath.Join(dir, "config.toml"), nil
}

func recordConnection() (proxyConfig, error) {
	path, err := legacyPath()
	if err != nil {
		return proxyConfig{}, err
	}
	raw, err := os.ReadFile(path)
	var legacy struct {
		Connection struct {
			Mode     string `toml:"mode"`
			Target   string `toml:"target"`
			CAFile   string `toml:"ca_file"`
			Insecure bool   `toml:"allow_insecure_tls"`
		} `toml:"connection"`
	}
	if err != nil || toml.Unmarshal(raw, &legacy) != nil {
		return proxyConfig{}, errors.New("KienzleDoku record zuerst einrichten. Die bisherige config.toml wird benötigt.")
	}
	v := legacy.Connection
	if v.Mode != "connect" {
		return proxyConfig{}, errors.New("KienzleDoku record muss auf „Über Connect“ eingestellt sein. Der Direktbetrieb wird nicht verwendet.")
	}
	return proxyConfig{Target: v.Target, CAFile: v.CAFile, AllowInsecureTLS: v.Insecure}, nil
}

func fromRecord() (config, error) {
	p, err := recordConnection()
	c := defaults()
	if err != nil {
		return c, err
	}
	c.T2med.Target, c.T2med.CAFile = p.Target, p.CAFile
	c.Modules["record"] = moduleConfig{Mode: "local", Enabled: true}
	return c, c.validate()
}

func invalidText(s string) bool {
	return strings.IndexFunc(s, unicode.IsControl) >= 0 || strings.TrimSpace(s) != s
}
func validPath(p string) bool {
	return p == "" || (filepath.IsAbs(p) && !invalidText(p) && filepath.Clean(p) == p)
}
func validOrigin(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || invalidText(raw) || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Opaque != "" || strings.ContainsAny(raw, "?#%\\") || strings.HasSuffix(u.Host, ":") || (u.Path != "" && u.Path != "/") {
		return false
	}
	_, err = targetURL("https://" + u.Host + "/aps/fhir/api/r4")
	return err == nil
}
func sameTarget(a, b string) bool {
	x, xe := targetURL(a)
	y, ye := targetURL(b)
	return xe == nil && ye == nil && strings.EqualFold(x.Hostname(), y.Hostname()) && portOrDefault(x) == portOrDefault(y)
}
func (c config) validate() error {
	t := c.T2med
	if _, e := targetURL(t.Target); e != nil {
		return errors.New("T2med erfordert ein HTTPS-Ziel mit dem Pfad /aps/fhir/api/r4.")
	}
	if !validPath(t.CAFile) || t.CDNPort < 1 || t.CDNPort > 65535 {
		return errors.New("T2med-CA oder CDN-Port ist ungültig.")
	}
	for _, raw := range t.LaunchURLs {
		if _, err := targetURL(raw); err != nil {
			return errors.New("Ungültige T2med-Aufrufadresse.")
		}
	}
	if len(c.Modules) != len(moduleIDs) {
		return errors.New("Die Modulliste ist unvollständig oder enthält unbekannte Module.")
	}
	for _, id := range moduleIDs {
		m, ok := c.Modules[id]
		if !ok || (m.Mode != "local" && m.Mode != "server") || (m.Mode == "server" && (id == "record" || id == "sms")) {
			return fmt.Errorf("Betriebsort für %s prüfen.", id)
		}
		if err := m.validateRoles(id); err != nil {
			return err
		}
		if m.hasDeviceSettings() {
			if id != "datenpflege" || m.Mode != "server" {
				return errors.New("Geräte werden am Datenpflege-Arbeitsplatz eingerichtet.")
			}
			if err := m.checkDevices(); err != nil {
				return err
			}
		}
		if !validPath(m.CAFile) || !validPath(m.Adapter) {
			return fmt.Errorf("Für %s sind absolute Dateipfade erforderlich.", id)
		}
		if m.Mode == "local" && (m.URL != "" || m.CAFile != "") {
			return fmt.Errorf("Für %s im lokalen Betrieb keine Modulserver-Adresse oder Server-CA eintragen.", id)
		}
		if m.Mode == "server" && (m.Enabled || m.URL != "") && !validOrigin(m.URL) {
			return fmt.Errorf("Für %s eine gültige HTTPS-Serveradresse ohne Pfad angeben.", id)
		}
		if (id == "record" || id == "ocr" && m.Mode == "server") && m.Adapter != "" {
			return fmt.Errorf("%s verwendet den eingebauten Starter.", id)
		}
	}
	return nil
}

func (c config) checkProxy(id string, supplied proxyConfig) error {
	m, ok := c.Modules[id]
	if !ok || !m.proxyAllowed(id, supplied.Role) {
		return errors.New("Dieses Modul ist hier nicht für den lokalen T2med-Zugriff aktiviert.")
	}
	t := c.T2med
	if !sameTarget(supplied.Target, t.Target) || supplied.CAFile != t.CAFile {
		return errors.New("T2med-Ziel oder Zertifikatseinstellungen weichen von der systemweiten Konfiguration ab.")
	}
	// KienzleDoku record can still send the historic flag. It never relaxes TLS.
	if supplied.AllowInsecureTLS && id != "record" {
		return errors.New("Für dieses Modul ist ein geprüftes T2med-Zertifikat erforderlich.")
	}
	return nil
}

type snapshot struct {
	Certificates []certificateInfo `json:"certificates"`
	Path         string            `json:"path"`
	Revision     string            `json:"revision"`
	Config       config            `json:"config"`
}

func readSnapshot(path string) (snapshot, error) {
	s := snapshot{Path: path, Config: defaults()}
	f, err := os.Open(path)
	if os.IsNotExist(err) {
		return s, nil
	}
	if err != nil {
		return s, errors.New("Systemkonfiguration ist nicht lesbar.")
	}
	defer f.Close()
	const limit = 1024 * 1024
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil || len(b) > limit {
		return s, errors.New("Konfiguration ist nicht lesbar oder zu groß.")
	}
	return decodeSnapshot(path, b)
}

func decodeSnapshot(path string, b []byte) (snapshot, error) {
	s := snapshot{Path: path}
	var err error
	var d diskConfig
	if err := toml.NewDecoder(bytes.NewReader(b)).DisallowUnknownFields().Decode(&d); err != nil || d.Version != 2 {
		return s, errors.New("Ungültige kienzledoku.toml. Schema 2 und Abschnittsnamen prüfen.")
	}
	s.Revision = fmt.Sprintf("%x", sha256.Sum256(b))
	s.Config, err = d.config()
	if err != nil {
		return s, err
	}
	m := s.Config.Modules["datenpflege"]
	if err := m.readDeviceSettings(); err != nil || m.checkDevices() != nil {
		return s, errDeviceFormat
	}
	if m.legacyService && m.hasDeviceSettings() {
		return s, errDeviceFormat
	}
	m.configPath, m.configRevision = path, s.Revision
	s.Config.Modules["datenpflege"] = m
	s.Config.T2med.AllowInsecureTLS = false
	s.Certificates, err = storedCertificates(s.Config.pins)
	if err != nil {
		return s, err
	}
	if s.Config.T2med.LaunchURLs == nil {
		s.Config.T2med.LaunchURLs = []string{}
	}
	return s, s.Config.validate()
}
func loadConfig(path string) (config, error) {
	s, err := readSnapshot(path)
	if err == nil && s.Revision == "" {
		err = errMissing
	}
	return s.Config, err
}

func saveConfig(path, revision string, c config) (snapshot, error) {
	return updateConfig(path, revision, c, nil)
}

// Only the dedicated confirmation and revocation actions can change trust.
// A stale form, CLI --enable or ordinary save cannot clear or add pins.
func updateConfig(path, revision string, c config, edit func(map[string]certificatePin) error) (snapshot, error) {
	var empty snapshot
	if err := c.validate(); err != nil {
		return empty, err
	}
	if m := c.Modules["datenpflege"]; m.Enabled && m.Mode == "server" && edit == nil {
		if err := m.checkDevices(); err != nil {
			return empty, err
		}
	}
	old, err := readSnapshot(path)
	if err != nil {
		return empty, err
	}
	if old.Revision != revision {
		return empty, errConflict
	}
	c.pins = old.Config.pins
	if edit != nil {
		if c.pins == nil {
			c.pins = make(map[string]certificatePin)
		}
		if err := edit(c.pins); err != nil {
			return empty, err
		}
	}
	for id, m := range c.Modules {
		prev := old.Config.Modules[id]
		m.Settings = prev.Settings
		// Do not rewrite untouched 2.0 modules when saving a pin or an unrelated role.
		if prev.legacyFlat && !m.forceRoles && m.Service != nil {
			m.legacyFlat, m.legacyService = true, prev.legacyService
		}
		c.Modules[id] = m
	}
	b, err := toml.Marshal(c.disk())
	if err != nil || len(b) > 1024*1024 {
		return empty, errors.New("Konfiguration kann nicht gespeichert werden.")
	}
	req := commitRequest{Revision: revision, Document: b, TrustEdit: edit != nil}
	if needsAdministrator(path) {
		return requestAdminSave(path, req)
	}
	return commitDocument(path, req)
}

// The writer always checks the revision again after authentication, under the lock.
func commitDocument(path string, req commitRequest) (snapshot, error) {
	var empty snapshot
	b := req.Document
	if len(b) == 0 || len(b) > 1024*1024 {
		return empty, errAdminInput
	}
	next, err := decodeSnapshot(path, b)
	if err != nil {
		return empty, err
	}
	if !req.TrustEdit {
		if m := next.Config.Modules["datenpflege"]; m.Enabled && m.Mode == "server" {
			if err = m.checkDevices(); err != nil {
				return empty, err
			}
		}
	}
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0755) != nil {
		return empty, errors.New("Konfigurationsordner kann nicht erstellt werden. Administratorrechte prüfen.")
	}
	lock, err := os.OpenFile(path+".lock", os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		if os.IsExist(err) {
			return empty, errors.New("Konfiguration wird gerade bearbeitet. Bitte später erneut versuchen.")
		}
		return empty, errors.New("Keine Schreibrechte im Konfigurationsordner. Administratorrechte prüfen.")
	}
	defer os.Remove(lock.Name())
	lock.Close()
	old, err := readSnapshot(path)
	if err != nil {
		return empty, err
	}
	if old.Revision != req.Revision {
		return empty, errConflict
	}
	if err := validateTrustChange(old.Config.pins, next.Config.pins, req.TrustEdit); err != nil {
		return empty, err
	}
	f, err := os.CreateTemp(dir, ".connect-*.tmp")
	if err != nil {
		return empty, errors.New("Temporäre Datei konnte nicht erstellt werden.")
	}
	defer os.Remove(f.Name())
	if _, err = f.Write(b); err == nil {
		err = f.Chmod(0644)
	}
	if err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil || os.Rename(f.Name(), path) != nil {
		return empty, errors.New("Speichern der Systemkonfiguration fehlgeschlagen.")
	}
	return readSnapshot(path)
}
func strictJSON(src io.Reader, dst any) bool {
	decoder := json.NewDecoder(src)
	decoder.DisallowUnknownFields()
	return decoder.Decode(dst) == nil && decoder.Decode(new(any)) == io.EOF
}
