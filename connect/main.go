// kienzleconnect is a launcher and a session-scoped HTTP credential proxy.
// The calling module owns patient selection, request bodies and write decisions.
package main

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var apiKey = embeddedAPIKey()

const capabilityHeader = "X-Kienzledoku-Connect-Token"

type proxyConfig struct {
	Role             string `json:"role,omitempty"`
	Target           string `json:"target"`
	CAFile           string `json:"ca_file"`
	AllowInsecureTLS bool   `json:"allow_insecure_tls"`
}

func targetURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || invalidText(raw) || strings.ContainsAny(raw, "?#%") || strings.HasSuffix(u.Host, ":") || u.Port() == "0" || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
		return nil, errors.New("ungueltiges HTTPS-FHIR-Ziel")
	}
	if strings.TrimSuffix(u.Path, "/") != "/aps/fhir/api/r4" || u.RawPath != "" {
		return nil, errors.New("ungueltiger FHIR-Basispfad")
	}
	if n, e := strconv.Atoi(portOrDefault(u)); e != nil || n < 1 || n > 65535 {
		return nil, errors.New("ungueltiger Port")
	}
	u.Path = strings.TrimRight(u.Path, "/")
	return u, nil
}
func portOrDefault(u *url.URL) string {
	if u.Port() != "" {
		return u.Port()
	}
	return "443"
}

func safePath(raw string) bool {
	for i := 0; i < 4; i++ {
		if strings.ContainsAny(raw, "\\\r\n\x00") || strings.HasPrefix(raw, "//") {
			return false
		}
		for _, p := range strings.Split(raw, "/") {
			if p == "." || p == ".." {
				return false
			}
		}
		decoded, err := url.PathUnescape(raw)
		if err != nil {
			return false
		}
		if decoded == raw {
			return true
		}
		raw = decoded
	}
	return false
}

// Only fixed categories leave the process. Raw errors may contain request URLs,
// OAuth headers or upstream response content and must never be exposed/logged.
func transportFailureReason(err error) string {
	var certificate *tls.CertificateVerificationError
	var dns *net.DNSError
	var network net.Error
	switch {
	case errors.Is(err, errPinMismatch):
		return "tls_certificate_changed"
	case errors.Is(err, errPinInvalid), errors.As(err, &certificate):
		return "tls_certificate"
	case errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return "permission_denied"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	case errors.Is(err, syscall.ENETUNREACH), errors.Is(err, syscall.EHOSTUNREACH):
		return "network_unreachable"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.As(err, &dns):
		return "dns"
	case errors.As(err, &network) && network.Timeout():
		return "timeout"
	case errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF),
		errors.Is(err, syscall.ECONNRESET), errors.Is(err, syscall.EPIPE):
		return "connection_closed"
	}
	detail := err.Error()
	if strings.Contains(detail, "http: invalid header") {
		return "invalid_request_header"
	}
	for _, marker := range []string{"malformed HTTP", "malformed MIME", "multiple Content-Length", "unsupported transfer encoding", "invalid Content-Length"} {
		if strings.Contains(detail, marker) {
			return "invalid_response"
		}
	}
	if strings.Contains(detail, "tls:") {
		return "tls_protocol"
	}
	return "transport"
}

type proxyMode string

const (
	recordProxy  proxyMode = "serve-stdio"
	ocrProxy     proxyMode = "serve-ocr-stdio"
	ocrCDNPrefix           = "/_ocr_cdn"
)

func proxyHandler(mode proxyMode, target *url.URL, token, localHost string, transport http.RoundTripper) http.Handler {
	return proxyWithCDN(mode, target, token, localHost, transport, 16570)
}
func proxyWithCDN(mode proxyMode, target *url.URL, token, localHost string, transport http.RoundTripper, cdnPort int) http.Handler {
	proxy := &httputil.ReverseProxy{
		Rewrite: func(p *httputil.ProxyRequest) {
			p.Out.URL.Scheme = target.Scheme
			p.Out.URL.Host = target.Host
			p.Out.Host = target.Host
			suffix := p.In.URL.Path
			rawSuffix := p.In.URL.EscapedPath()
			if suffix == "/" {
				suffix = ""
				rawSuffix = ""
			}
			p.Out.URL.Path = target.Path + suffix
			p.Out.URL.RawPath = target.EscapedPath() + rawSuffix
			p.Out.URL.RawQuery = p.In.URL.RawQuery // preserve exact query encoding
			p.Out.URL.ForceQuery = p.In.URL.ForceQuery
			for key := range p.Out.Header {
				if strings.EqualFold(key, "X-API-Key") || strings.EqualFold(key, capabilityHeader) || strings.EqualFold(key, "Forwarded") || strings.HasPrefix(strings.ToLower(key), "x-forwarded-") {
					delete(p.Out.Header, key)
				}
			}
			if prefix := cdnPrefix(mode, suffix); prefix != "" {
				// The document service receives only the module's bearer credential.
				headers := make(http.Header)
				for _, name := range []string{"Authorization", "Accept", "Accept-Encoding"} {
					for _, value := range p.Out.Header.Values(name) {
						headers.Add(name, value)
					}
				}
				p.Out.Header = headers
				p.Out.URL.Host = net.JoinHostPort(target.Hostname(), strconv.Itoa(cdnPort))
				p.Out.Host = p.Out.URL.Host
				p.Out.URL.Path = strings.TrimPrefix(suffix, prefix)
				p.Out.URL.RawPath = strings.TrimPrefix(rawSuffix, prefix)
			} else {
				p.Out.Header.Set("X-API-Key", apiKey)
			}
		},
		Transport: transport,
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusBadGateway)
			message := "T2med konnte nicht gelesen werden. Verbindung und TLS-Einstellungen pruefen."
			if r.Method != http.MethodGet && r.Method != http.MethodHead && r.Method != http.MethodOptions {
				message = "T2med-Antwort fehlt. Schreibausgang in T2med pruefen; nicht automatisch wiederholen."
			}
			if errors.Is(err, errPinMismatch) {
				message = "Serverzertifikat geändert. Fingerabdruck in Connect prüfen und erneut freigeben."
			}
			json.NewEncoder(w).Encode(map[string]string{
				"error": "connect_transport", "reason": transportFailureReason(err), "message": message,
			})
		},
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		supplied := r.Header.Values(capabilityHeader)
		if r.Host != localHost || len(supplied) != 1 || subtle.ConstantTimeCompare([]byte(supplied[0]), []byte(token)) != 1 || r.Header.Get("Origin") != "" {
			http.Error(w, "Connect-Zugriff verweigert", http.StatusForbidden)
			return
		}
		if r.URL.IsAbs() || !safePath(r.URL.EscapedPath()) || r.Header.Get("Upgrade") != "" {
			http.Error(w, "Ungueltiger Request", http.StatusBadRequest)
			return
		}
		if strings.HasPrefix(r.URL.Path, ocrCDNPrefix) || strings.HasPrefix(r.URL.Path, "/_cdn") {
			prefix := cdnPrefix(mode, r.URL.Path)
			if prefix == "" || r.Method != http.MethodGet || !strings.HasPrefix(r.URL.EscapedPath(), prefix+"/cdn/") || len(r.Header.Values("Authorization")) != 1 || !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
				http.Error(w, "CDN-Aufruf nicht erlaubt", http.StatusForbidden)
				return
			}
		}
		if proxyModule(mode) == "befundwand" && r.Method != http.MethodGet {
			http.Error(w, "Befundwand erlaubt nur Lesezugriffe", http.StatusMethodNotAllowed)
			return
		}
		if proxyModule(mode) == "datenpflege" && !datenpflegeRequest(r) {
			http.Error(w, "Methode für Datenpflege nicht erlaubt", http.StatusMethodNotAllowed)
			return
		}
		if mode == ocrProxy && r.Method != http.MethodGet && !(r.Method == http.MethodPost && r.URL.Path == "/Observation") {
			http.Error(w, "Methode fuer OCR nicht erlaubt", http.StatusMethodNotAllowed)
			return
		}
		switch r.Method {
		case "GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS":
		default:
			http.Error(w, "Methode nicht erlaubt", http.StatusMethodNotAllowed)
			return
		}
		// Connection-nominated credential headers must not silently remove OAuth.
		for _, value := range r.Header.Values("Connection") {
			for _, name := range strings.Split(value, ",") {
				name = strings.TrimSpace(name)
				if strings.EqualFold(name, "Authorization") || strings.EqualFold(name, "X-API-Key") || strings.EqualFold(name, capabilityHeader) {
					http.Error(w, "Ungueltige Verbindungsheader", http.StatusBadRequest)
					return
				}
			}
		}
		ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
		defer cancel()
		proxy.ServeHTTP(w, r.WithContext(ctx))
	})
}

func serve(mode proxyMode, input io.Reader, output io.Writer) error {
	return serveAt(systemPath(), mode, input, output)
}
func serveAt(path string, mode proxyMode, input io.Reader, output io.Writer) error {
	reader := bufio.NewReaderSize(input, 32769)
	line, err := reader.ReadSlice('\n')
	if err != nil || len(line) > 32768 {
		return errors.New("ungueltiger Startauftrag")
	}
	var cfg proxyConfig
	if !strictJSON(strings.NewReader(string(line)), &cfg) || strings.TrimSpace(string(line)) == "null" {
		return errors.New("Ungültiger Startauftrag.")
	}
	c, err := loadConfig(path)
	if err != nil {
		return err
	}
	id := proxyModule(mode)
	if cfg == (proxyConfig{}) && id != "record" {
		cfg = proxyConfig{Target: c.T2med.Target, CAFile: c.T2med.CAFile}
	}
	// Keep the initial role for every subsequent dial, even if the other
	// role is activated while this session is open.
	if cfg.Role == "" {
		cfg.Role = c.Modules[id].proxyRole(id)
	}
	if err := c.checkProxy(id, cfg); err != nil {
		return err
	}
	cfg.Target = c.T2med.Target
	target, err := targetURL(cfg.Target)
	if err != nil {
		return err
	}
	transport, err := sessionTransport(path, id, c, cfg)
	if err != nil {
		return err
	}
	// Disable keep-alive avoids transport replay on stale reused connections,
	// including POSTs with idempotency headers. No redirect-following client.
	defer transport.CloseIdleConnections()
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return errors.New("lokale Schnittstelle nicht verfuegbar")
	}
	tokenBytes := make([]byte, 32)
	if _, err := rand.Read(tokenBytes); err != nil {
		listener.Close()
		return err
	}
	token := base64.RawURLEncoding.EncodeToString(tokenBytes)
	server := &http.Server{Handler: proxyWithCDN(mode, target, token, listener.Addr().String(), transport, c.T2med.CDNPort),
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 60 * time.Second, WriteTimeout: 65 * time.Second,
		IdleTimeout: 15 * time.Second, MaxHeaderBytes: 32768}
	defer server.Close()
	go server.Serve(listener)
	handshake := map[string]any{"url": "http://" + listener.Addr().String(), "token": token}
	if id == "datenpflege" {
		handshake["target"] = target.String()
		handshake["launch_urls"] = c.T2med.LaunchURLs
		handshake["cdn_port"] = c.T2med.CDNPort
	}
	if mode == ocrProxy {
		handshake["ocr"] = 1
	}
	if err := json.NewEncoder(output).Encode(handshake); err != nil {
		return err
	}
	// Parent owns this session. Pipe closure ends the listener and credentials.
	io.Copy(io.Discard, reader)
	return nil
}

// A Windows release uses its bundled interpreter. A PATH lookup can resolve
// Microsoft's Python Store alias instead of Python, producing exit status 9009.
func recordRuntime(root, platform, override string) (string, string, error) {
	script := filepath.Join(root, "kienzledoku.py")
	if info, err := os.Stat(script); err != nil || !info.Mode().IsRegular() {
		message := "Die Record-Programmdateien fehlen neben Connect. Connect ist nur ein Baustein, kein Installer. "
		if platform == "windows" {
			message += "Bitte zuerst das Windows-Build-Paket entpacken und windows\\build.cmd ausfuehren, danach das erzeugte Record-Setup installieren."
		} else {
			message += "Bitte den Record-Installer fuer diese Plattform ausfuehren."
		}
		return "", "", errors.New(message)
	}
	if override != "" {
		if platform == "windows" {
			info, err := os.Stat(override)
			if !filepath.IsAbs(override) || err != nil || !info.Mode().IsRegular() {
				return "", "", errors.New("KIENZLEDOKU_PYTHON muss auf eine vorhandene Python-EXE mit absolutem Pfad zeigen. Alternativ die Variable entfernen und die gebuendelte Record-Laufzeit verwenden.")
			}
		}
		return override, script, nil
	}
	if platform == "windows" {
		python := filepath.Join(root, "runtime", "pythonw.exe")
		if info, err := os.Stat(python); err == nil && info.Mode().IsRegular() {
			return python, script, nil
		}
		return "", "", errors.New("Die gebuendelte Record-Laufzeit runtime\\pythonw.exe fehlt. Bitte das vollstaendige Record-Paket installieren. Die einzeln heruntergeladene Connect-EXE reicht nicht aus.")
	}
	for _, rel := range []string{"venv/bin/python3", ".venv/bin/python3"} {
		python := filepath.Join(root, filepath.FromSlash(rel))
		if info, err := os.Stat(python); err == nil && info.Mode().IsRegular() {
			return python, script, nil
		}
	}
	python, err := exec.LookPath("python3")
	if err != nil {
		return "", "", errors.New("Python-Laufzeit fehlt. Bitte den Record-Installer fuer diese Plattform erneut ausfuehren.")
	}
	return python, script, nil
}

// A one-shot URL pipe may end with LF or CRLF. Embedded control characters
// remain invalid; they must never become a second launch or a CLI argument.
func readLaunchURL(input io.Reader) (string, error) {
	data, err := io.ReadAll(io.LimitReader(input, 65537))
	if err != nil || len(data) > 65536 {
		return "", errors.New("ungueltiger Aufruf")
	}
	link := strings.TrimSuffix(string(data), "\n")
	link = strings.TrimSuffix(link, "\r")
	if link == "" || strings.ContainsAny(link, "\r\n\x00") {
		return "", errors.New("ungueltiger Aufruf")
	}
	return link, nil
}

func proxyModule(mode proxyMode) string {
	if mode == recordProxy {
		return "record"
	}
	for _, id := range moduleIDs {
		if id != "record" && string(mode) == "serve-"+id+"-stdio" {
			return id
		}
	}
	return ""
}

func cdnPrefix(mode proxyMode, path string) string {
	if mode == ocrProxy && strings.HasPrefix(path, ocrCDNPrefix+"/cdn/") {
		return ocrCDNPrefix
	}
	switch proxyModule(mode) {
	case "ocr", "befundwand", "datenpflege":
		if strings.HasPrefix(path, "/_cdn/cdn/") {
			return "/_cdn"
		}
	}
	return ""
}
