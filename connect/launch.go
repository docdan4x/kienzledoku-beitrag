package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode/utf8"
)

type activation struct {
	module string
	fields map[string]string
	link   string
}

var errLink = errors.New("Ungültiger oder widersprüchlicher KienzleDoku-Aufruf.")

func parseActivation(raw string, t t2medConfig) (activation, error) {
	var a activation
	if len(raw) > 65536 || !utf8.ValidString(raw) || invalidText(raw) || !strings.HasPrefix(raw, "kienzledoku://") || strings.Contains(raw, "#") {
		return a, errLink
	}
	u, err := url.Parse(raw)
	if err != nil || u.User != nil || u.Opaque != "" || u.RawPath != "" || (u.Path != "" && u.Path != "/") {
		return a, errLink
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return a, errLink
	}
	id := u.Host
	if id != "" && id != "record" && id != "ocr" {
		return a, errLink
	}
	for k, values := range q {
		if len(values) != 1 || values[0] == "" || invalidText(values[0]) || !utf8.ValidString(values[0]) {
			return a, errLink
		}
		switch k {
		case "aktion", "action":
			if id != "" && id != values[0] {
				return a, errLink
			}
			id = values[0]
		case "kontextId", "fhirBasisUrl", "oAuthToken", "geraet":
		default:
			return a, errLink
		}
	}
	if id == "" {
		id = "record"
	}
	if n := q.Get("geraet"); n != "" && (id != "datenpflege" || !deviceNumber.MatchString(n)) {
		return a, errLink
	}
	if !knownModule(id) || q.Get("kontextId") == "" || q.Get("fhirBasisUrl") == "" || id != "record" && q.Get("oAuthToken") == "" {
		return a, errLink
	}
	base := q.Get("fhirBasisUrl")
	allowed := sameTarget(base, t.Target)
	for _, raw := range t.LaunchURLs {
		allowed = allowed || sameTarget(base, raw)
	}
	if !allowed {
		return a, errors.New("Die T2med-Adresse des Aufrufs ist nicht freigegeben.")
	}
	q.Del("action")
	q.Del("aktion")
	fields := map[string]string{}
	for key := range q {
		fields[key] = q.Get(key)
	}
	// 1.9.2 checks the full URL against its own configuration. Only aliases
	// explicitly authorised in the system file may map to the actual FHIR target.
	authority := ""
	if id == "record" {
		authority = "record"
		q.Set("fhirBasisUrl", t.Target)
	} else {
		q.Set("aktion", id)
	}
	link := "kienzledoku://" + authority + "?" + q.Encode()
	if len(link) > 65536 {
		return a, errLink
	}
	return activation{id, fields, link}, nil
}

func knownModule(id string) bool {
	for _, item := range moduleIDs {
		if item == id {
			return true
		}
	}
	return false
}

func installedRecordRoot() string {
	exe, _ := os.Executable()
	root := filepath.Dir(exe)
	if filePresent(filepath.Join(root, "kienzledoku.py")) {
		return root
	}
	switch runtime.GOOS {
	case "darwin":
		const preferred = "/Applications/KienzleDoku record.app/Contents/Resources/payload"
		if filePresent(filepath.Join(preferred, "kienzledoku.py")) {
			return preferred
		}
		return "/Applications/KienzleDoku.app/Contents/Resources/payload"
	case "windows":
		return filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", "kienzledoku record")
	default:
		home, _ := os.UserHomeDir()
		base := os.Getenv("XDG_DATA_HOME")
		if base == "" {
			base = filepath.Join(home, ".local", "share")
		}
		return filepath.Join(base, "kienzledoku")
	}
}
func filePresent(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.Mode().IsRegular()
}

// This bridge runs inside a fresh isolated interpreter. The installed Record
// files are untouched. Bind its existing optional binary argument to this
// executable and refuse direct mode even if settings change during startup.
// No URL or patient data is passed in arguments or the environment.
const recordBridge = `
import sys, runpy, functools
root, entry, binary = sys.argv[1:4]
sys.argv = [entry] + sys.argv[4:]
sys.path.insert(0,root)
import kienzledoku_connect as legacy
legacy.ConnectProxy = functools.partial(legacy.ConnectProxy, binary=binary)
import kienzledoku_config as config
original = config.load
def via_connect(*args, **kwargs):
    cfg = original(*args, **kwargs)
    if cfg["connection"]["mode"] != "connect":
        raise RuntimeError("Record benötigt den Connect-Modus")
    return cfg
config.load = via_connect
runpy.run_path(entry, run_name="__main__")
`

func recordCommand(c config) (*exec.Cmd, error) {
	p, err := recordConnection()
	if err != nil {
		return nil, err
	}
	if err = c.checkProxy("record", p); err != nil {
		return nil, err
	}
	root := installedRecordRoot()
	override := os.Getenv("KIENZLEDOKU_PYTHON")
	macClient := filepath.Join(filepath.Dir(root), "client.py")
	unified := runtime.GOOS == "darwin" && filePresent(macClient)
	if unified && override == "" {
		for _, p := range []string{"/opt/homebrew/opt/python@3.12/bin/python3.12", "/Library/Frameworks/Python.framework/Versions/3.12/bin/python3.12", "/opt/homebrew/bin/python3.12", "/usr/local/opt/python@3.12/bin/python3.12", "/opt/local/bin/python3.12", "/usr/local/bin/python3.12"} {
			if filePresent(p) {
				override = p
				break
			}
		}
		if override == "" {
			return nil, errors.New("Die Python-3.12-Laufzeit für Record fehlt.")
		}
	}
	if runtime.GOOS == "linux" && override == "" {
		runs, _ := filepath.Glob(filepath.Join(root, "venvs", "client-v6-*-py*", "bin", "python3"))
		if len(runs) > 0 {
			override = runs[len(runs)-1]
		}
	}
	python, script, err := recordRuntime(root, runtime.GOOS, override)
	if err != nil {
		return nil, err
	}
	if unified {
		script = macClient
	}
	binary, err := os.Executable()
	if err != nil {
		return nil, errors.New("Connect-Pfad nicht verfügbar.")
	}
	cmd := exec.Command(python, "-I", "-B", "-c", recordBridge, root, script, binary, "--from-connect", "--deep-link-stdin")
	cmd.Dir = filepath.Dir(script)
	return cmd, nil
}

func adapterCommand(id string, m moduleConfig) (*exec.Cmd, error) {
	if m.Adapter == "" || !filePresent(m.Adapter) {
		return nil, fmt.Errorf("Für %s ist noch kein kompatibler Modulstarter eingerichtet.", id)
	}
	binary, err := os.Executable()
	if err != nil {
		return nil, errors.New("Connect-Pfad nicht verfügbar.")
	}
	if self, e := os.Stat(binary); e == nil {
		if other, e := os.Stat(m.Adapter); e == nil && os.SameFile(self, other) {
			return nil, errors.New("Connect darf nicht sein eigener Modulstarter sein.")
		}
	}
	cmd := exec.Command(m.Adapter, "--from-connect", "--deep-link-stdin")
	cmd.Dir = filepath.Dir(m.Adapter)
	cmd.Env = append(os.Environ(), "KIENZLEDOKU_CONNECT_BINARY="+binary, "KIENZLEDOKU_CONFIG="+systemPath(), "KIENZLEDOKU_MODULE="+id)
	return cmd, nil
}

func dispatch(c config, raw string) error {
	return dispatchWithBrowser(c, raw, openBrowser)
}
func dispatchWithBrowser(c config, raw string, open func(string) error) error {
	a, err := parseActivation(raw, c.T2med)
	if err != nil {
		return err
	}
	m := c.Modules[a.module].roles(a.module)
	if !m.Enabled {
		if m.Service != nil && m.Service.Enabled {
			return fmt.Errorf("Für %s ist nur der Dienst freigegeben. Bitte den Arbeitsplatz in Connect aktivieren.", a.module)
		}
		return fmt.Errorf("Das Modul %s ist deaktiviert. Bitte in Connect einrichten.", a.module)
	}
	if a.module == "datenpflege" {
		return launchDatenpflege(c, a, open)
	}
	if webHeader(a.module) != "" && m.Mode == "server" {
		return launchWebModule(c, a, open)
	}
	if a.module == "sumup" {
		return errors.New("Im lokalen Betrieb startet der SumUp-Dienst Connect. Am Arbeitsplatz bitte Serverbetrieb wählen.")
	}
	var cmd *exec.Cmd
	if a.module == "record" {
		cmd, err = recordCommand(c)
	} else {
		cmd, err = adapterCommand(a.module, m)
	}
	if err != nil {
		return err
	}
	return sendLink(cmd, a.link)
}

func sendLink(cmd *exec.Cmd, link string) error {
	input, err := cmd.StdinPipe()
	if err != nil {
		return errors.New("Startkanal konnte nicht geöffnet werden.")
	}
	if err = cmd.Start(); err != nil {
		input.Close()
		return errors.New("Modul konnte nicht gestartet werden. Installation prüfen.")
	}
	allowRecordForeground(cmd.Process.Pid)
	_, sendErr := io.WriteString(input, link)
	input.Close()
	if err = cmd.Wait(); err != nil {
		return errors.New("Modul wurde mit einem Fehler beendet. Einrichtung und Modulprotokoll prüfen.")
	}
	if sendErr != nil {
		return errors.New("Aufruf konnte nicht übergeben werden.")
	}
	return nil
}
