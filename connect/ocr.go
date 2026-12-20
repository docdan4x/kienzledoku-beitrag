package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

func openBrowser(browserURL string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("/usr/bin/open", browserURL)
	case "windows":
		cmd = exec.Command("rundll32.exe", "url.dll,FileProtocolHandler", browserURL)
	default:
		cmd = exec.Command("xdg-open", browserURL)
	}
	if err := cmd.Start(); err != nil {
		return errors.New("Browser konnte nicht geoeffnet werden")
	}
	return cmd.Process.Release()
}

// The server authenticates and creates the browser session. This marker only
// selects the application protocol. Do not reuse the T2med credential proxy.
func webHeader(id string) string {
	switch id {
	case "ocr":
		return "X-OCR-Request"
	case "sumup":
		return "X-SumUp-Request"
	case "befundwand":
		return "X-Befundwand-Request"
	}
	return ""
}

func launchWebModule(c config, a activation, open func(string) error) error {
	ep, err := c.endpoint(a.module)
	if err != nil {
		return err
	}
	cfg, err := ep.clientTLS(c.pins)
	if err != nil {
		return err
	}
	origin := strings.TrimSuffix(c.Modules[a.module].URL, "/")
	link, err := webBrowserURL(a.module, origin, a.fields, &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second})
	if err != nil {
		return err
	}
	return open(link)
}

// Retain the OCR-specific entry point used by its protocol regression tests.
func ocrBrowserURL(origin string, args map[string]string, tr http.RoundTripper) (string, error) {
	return webBrowserURL("ocr", origin, args, tr)
}

func webBrowserURL(id, origin string, args map[string]string, tr http.RoundTripper) (string, error) {
	marker := webHeader(id)
	if marker == "" || !validOrigin(origin) || tr == nil {
		return "", errEndpoint
	}
	if len(args) != 3 || args["kontextId"] == "" || args["oAuthToken"] == "" || args["fhirBasisUrl"] == "" {
		return "", errLink
	}
	for _, v := range args {
		if invalidText(v) {
			return "", errLink
		}
	}
	if _, err := targetURL(args["fhirBasisUrl"]); err != nil {
		return "", errLink
	}
	origin = strings.TrimSuffix(origin, "/")
	body, err := json.Marshal(args)
	if err != nil {
		return "", errLink
	}
	req, err := http.NewRequest(http.MethodPost, origin+"/api/launch", bytes.NewReader(body))
	if err != nil {
		return "", errEndpoint
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(marker, "1")
	if id == "befundwand" {
		owner, err := befundwandOwner(origin)
		if err != nil {
			return "", errors.New("Befundwand-Sitzungskennung nicht verfügbar.")
		}
		req.Header.Set("X-Befundwand-Client", owner)
	}
	// A single round trip never follows a redirect, even for 307/308.
	client := &http.Client{Transport: tr, Timeout: 60 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	res, err := client.Do(req)
	if err != nil {
		if errors.Is(err, errPinMismatch) {
			return "", errPinMismatch
		}
		return "", errors.New("Modulserver nicht erreichbar oder Zertifikat ungültig. Verbindung in Connect prüfen.")
	}
	defer res.Body.Close()
	rejected := errors.New("Der Modulserver hat keinen gültigen Startcode geliefert.")
	if id == "befundwand" && res.StatusCode != http.StatusOK {
		switch res.StatusCode {
		case 401, 403:
			return "", errors.New("Befundwand: T2med-Kontext oder Adresse nicht freigegeben. Bitte erneut aus T2med starten.")
		case 409:
			return "", errors.New("Bitte den vorherigen Druckdialog schließen und nach der Bereinigung erneut öffnen.")
		case 429:
			return "", errors.New("Befundwand ist belegt. Bitte kurz warten.")
		case 502, 503:
			return "", errors.New("Bitte die Connect-Einrichtung auf dem Befundserver prüfen.")
		}
	}
	if res.StatusCode != http.StatusOK {
		return "", rejected
	}
	data, err := io.ReadAll(io.LimitReader(res.Body, 2049))
	if err != nil || len(data) > 2048 {
		return "", rejected
	}
	// Require exactly one "code", including rejecting duplicate keys.
	dec := json.NewDecoder(bytes.NewReader(data))
	start, _ := dec.Token()
	key, _ := dec.Token()
	var code string
	if start != json.Delim('{') || key != "code" || dec.Decode(&code) != nil || dec.More() {
		return "", rejected
	}
	if end, e := dec.Token(); e != nil || end != json.Delim('}') || dec.Decode(new(any)) != io.EOF {
		return "", rejected
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(code)
	if err != nil || len(code) != 43 || len(raw) != 32 {
		return "", rejected
	}
	return origin + "/#" + code, nil
}
