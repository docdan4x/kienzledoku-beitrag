package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"time"
)

//go:embed ui/*
var assets embed.FS

func testModule(id string, c config) (string, error) {
	if id != "t2med" && id != "cdn" {
		m, ok := c.Modules[id]
		if !ok {
			return "", errors.New("Unbekanntes Modul.")
		}
		m = m.roles(id)
		if !m.Enabled && m.Service != nil && m.Service.Enabled {
			return testService(id, c, true)
		}
		if !m.Enabled {
			return "", errors.New("Modul zuerst aktivieren.")
		}
		if id == "record" {
			_, err := recordCommand(c)
			return "Record gefunden. Die Verbindungsdaten stimmen überein.", err
		}
		if m.Mode == "local" {
			_, err := adapterCommand(id, m)
			return "Lokaler Modulstarter gefunden.", err
		}
	}
	r := inspectCertificate(context.Background(), id, c)
	if r.Error != "" {
		return "", errors.New(r.Error)
	}
	if !r.Allowed {
		if r.Previous != "" && r.Previous != r.SHA256 {
			return "", errPinMismatch
		}
		return "", fmt.Errorf("TLS-Verbindung gesperrt. %s", r.Result)
	}
	if r.Previous != "" {
		return "TLS-Verbindung erfolgreich. Zertifikatsbindung bestätigt.", nil
	}
	return "TLS-Verbindung erfolgreich und Zertifikat geprüft.", nil
}

func newSettingsHandler(path, host, token string, stop chan struct{}) settingsHandler {
	return settingsHandler{path: path, host: host, token: token, close: stop, pair: &pairSession{}, reviews: &reviewStore{byModule: map[string]review{}}}
}

type settingsHandler struct {
	path, host, token string
	close             chan struct{}
	reviews           *reviewStore
	pairOnly          *pairScope
	pair              *pairSession
}

func reply(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}

func (s settingsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; frame-ancestors 'none'; form-action 'none'; base-uri 'none'")
	fail := func(code int, msg string) { reply(w, code, map[string]string{"error": msg}) }
	if r.Host != s.host || r.URL.IsAbs() || r.URL.RawQuery != "" || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+s.host) {
		fail(403, "Ungültige Adresse.")
		return
	}
	if s.pairOnly != nil {
		switch r.URL.Path {
		case "/pairing", "/pairing.js", "/pairing.css", "/style.css", "/connect.svg", "/api/pairing", "/api/close":
		default:
			fail(403, "Nur die iPad-Kopplung ist verfügbar.")
			return
		}
	}
	if r.Method == "GET" {
		if file, ok := map[string]struct{ name, mimeType string }{
			"/":                      {"index.html", "text/html; charset=utf-8"},
			"/pairing":               {"pairing.html", "text/html; charset=utf-8"},
			"/pairing.js":            {"pairing.js", "text/javascript; charset=utf-8"},
			"/pairing.css":           {"pairing.css", "text/css; charset=utf-8"},
			"/devices.js":            {"devices.js", "text/javascript; charset=utf-8"},
			"/app.js":                {"app.js", "text/javascript; charset=utf-8"},
			"/style.css":             {"style.css", "text/css; charset=utf-8"},
			"/go-qrcode-LICENSE.txt": {"go-qrcode-LICENSE.txt", "text/plain; charset=utf-8"},
			"/connect.svg":           {"connect.svg", "image/svg+xml"},
		}[r.URL.Path]; ok {
			b, err := assets.ReadFile("ui/" + file.name)
			if err != nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", file.mimeType)
			w.Write(b)
			return
		}
	}
	if subtle.ConstantTimeCompare([]byte(s.token), []byte(r.Header.Get("X-Connect-Session"))) != 1 {
		fail(403, "Sitzung abgelaufen. Connect erneut öffnen.")
		return
	}
	if r.Method == "GET" && r.URL.Path == "/api/config" {
		current, e := readSnapshot(s.path)
		if e != nil {
			fail(422, e.Error())
			return
		}
		if current.Revision == "" {
			if initial, e := fromRecord(); e == nil {
				current.Config = initial
			}
		}
		reply(w, 200, current)
		return
	}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if r.Method != "POST" || media != "application/json" || r.Header.Get("Origin") != "http://"+s.host {
		fail(403, "Ungültige Anfrage.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 131072)
	if r.URL.Path == "/api/close" {
		reply(w, 200, struct{}{})
		select {
		case s.close <- struct{}{}:
		default:
		}
		return
	}
	if r.URL.Path == "/api/devices" {
		s.devices(w, r)
		return
	}
	if r.URL.Path == "/api/pairing" {
		s.pairing(w, r)
		return
	}
	var action settingsAction
	if !strictJSON(r.Body, &action) {
		fail(400, "Ungültige Eingabe.")
		return
	}
	if err := action.Config.validate(); err != nil && r.URL.Path != "/api/revoke" {
		fail(422, err.Error())
		return
	}
	switch r.URL.Path {
	case "/api/config", "/api/pin", "/api/revoke":
		var current snapshot
		var err error
		switch r.URL.Path {
		case "/api/config":
			current, err = saveConfig(s.path, action.Revision, action.Config)
		case "/api/pin":
			current, err = s.approve(r.Context(), action)
		case "/api/revoke":
			current, err = s.revoke(action)
		}
		if errors.Is(err, errConflict) {
			fail(409, err.Error())
			return
		}
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(w, 200, current)
	case "/api/test":
		id := action.Module
		if action.Role == serviceRoleName {
			msg, e := testService(id, action.Config, false)
			if e != nil {
				fail(422, e.Error())
				return
			}
			reply(w, 200, map[string]string{"message": msg})
			return
		}
		if action.Role != "" {
			if e := action.Config.Modules[id].checkRole(id, action.Role); e != nil {
				fail(422, e.Error())
				return
			}
		}
		if id == "t2med" || id == "cdn" || action.Config.Modules[id].Mode == "server" {
			list, e := s.preview(r.Context(), action)
			if errors.Is(e, errConflict) {
				fail(409, e.Error())
				return
			}
			if e != nil {
				fail(422, e.Error())
				return
			}
			reply(w, 200, map[string]any{"certificates": list})
			return
		}
		message, err := testModule(action.Module, action.Config)
		if err != nil {
			fail(422, err.Error())
			return
		}
		reply(w, 200, map[string]string{"message": message})
	default:
		fail(404, "Unbekannte Aktion.")
	}
}

func settings(path string, terminal io.Writer) error {
	return serveSettings(path, terminal, openBrowser, nil)
}

func serveSettings(path string, terminal io.Writer, open func(string) error, scope *pairScope) error {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return errors.New("Lokale Einstellungen können nicht geöffnet werden.")
	}
	defer ln.Close()
	var key [32]byte
	if _, e := rand.Read(key[:]); e != nil {
		return errors.New("Sitzung konnte nicht erstellt werden.")
	}
	s := newSettingsHandler(path, ln.Addr().String(), base64.RawURLEncoding.EncodeToString(key[:]), make(chan struct{}, 1))
	s.pairOnly = scope
	page, lifetime := "/", 30*time.Minute
	if scope != nil {
		page, lifetime = "/pairing", 65*time.Minute
	}
	httpd := &http.Server{Handler: s, ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 180 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 16384, ErrorLog: log.New(io.Discard, "", 0)}
	defer httpd.Close()
	done := make(chan error, 1)
	go func() { done <- httpd.Serve(ln) }()
	link := "http://" + s.host + page + "#" + s.token
	if terminal != nil {
		fmt.Fprintln(terminal, "Lokale Einstellungen für 30 Minuten. Diese einmalige Adresse vertraulich behandeln.")
		fmt.Fprintln(terminal, link)
	} else if err := open(link); err != nil {
		return err
	}
	select {
	case <-done:
		return errors.New("Die Konfigurationsseite wurde unerwartet beendet.")
	case <-s.close:
	case <-time.After(lifetime):
	}
	// Browsers can hold speculative connections in StateNew for up to five seconds.
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Second)
	defer cancel()
	return httpd.Shutdown(ctx)
}
