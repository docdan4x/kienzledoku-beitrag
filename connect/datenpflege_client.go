package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const dpProtocol = "datenpflege/1.1"

var (
	errDPList  = errors.New("iPad-Liste nicht verfügbar. Serveradresse, Zertifikat und Datenpflege ab Version 1.1 prüfen.")
	errDPGone  = errors.New("Das ausgewählte iPad ist unbekannt oder wurde gelöscht. Die Auswahl in Connect prüfen.")
	errDPStale = errors.New("Das iPad wurde zwischenzeitlich geändert. Bitte die Liste neu laden und erneut prüfen.")
	errDPBusy  = errors.New("Das ausgewählte iPad wird gerade verwendet.")
	errDPCode  = errors.New("Dieser Kopplungscode wurde ersetzt. Bitte die Kopplung erneut öffnen.")
)

type practiceDevice struct {
	Tablet   string `json:"tablet"`
	Number   int    `json:"number"`
	Label    string `json:"label"`
	Paired   *bool  `json:"paired"`
	Revision string `json:"revision"`
}

func validDeviceLabel(label string) bool {
	return label != "" && utf8.ValidString(label) && !invalidText(label) && utf8.RuneCountInString(label) <= 60 &&
		!strings.ContainsAny(label, "<>") && strings.IndexFunc(label, func(r rune) bool { return unicode.Is(unicode.C, r) }) == -1
}

func validDeviceRevision(revision string) bool {
	return len(revision) > 0 && len(revision) <= 1024 && strings.IndexFunc(revision, unicode.IsControl) == -1
}

func (d practiceDevice) valid() bool {
	return deviceName.MatchString(d.Tablet) && d.Number >= 1 && d.Number <= 999 && d.Paired != nil &&
		validDeviceRevision(d.Revision) && !invalidText(d.Label) && utf8.RuneCountInString(d.Label) <= 80
}

// Do not attach any workstation secrets or use the T2med transport here.
type dpClient struct {
	client *http.Client
	origin string
}

func newDPClient(c config) (*dpClient, error) {
	m := c.Modules["datenpflege"]
	if !m.Enabled || m.Mode != "server" {
		return nil, errors.New("Am Arbeitsplatz für Datenpflege den Serverbetrieb aktivieren.")
	}
	ep, err := c.endpoint("datenpflege")
	if err != nil {
		return nil, err
	}
	tlsCfg, err := ep.clientTLS(c.pins)
	if err != nil {
		return nil, err
	}
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: tlsCfg, DisableKeepAlives: true, TLSHandshakeTimeout: 10 * time.Second},
		Timeout: 65 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &dpClient{client: client, origin: strings.TrimSuffix(m.URL, "/")}, nil
}

type dpResponse struct {
	OK          bool
	Code        string
	Devices     []practiceDevice
	Device      *practiceDevice
	Paired      *bool
	Stale       bool
	Pin, Ticket string
	Expires     int64
}

// Only the selected tablet's launch receives the three validated T2med fields.
// Never relay a raw upstream response, a URL error or a redirect to the browser.
func (d *dpClient) post(ctx context.Context, path string, fields map[string]any) (*dpResponse, error) {
	status, limit := http.StatusOK, int64(4096)
	var failed error
	switch path {
	case "/devices.php":
		failed, limit = errDPList, 2<<20
	case "/pairing.php":
		failed = errors.New("Kopplung nicht bestätigt. Verbindung und Version des Datenpflege-Servers prüfen.")
	case "/launch.php":
		status = http.StatusCreated
		failed = errors.New("Start der Datenpflege nicht bestätigt. iPad und Server prüfen und bei Bedarf neu starten.")
	default:
		return nil, errEndpoint
	}
	if path != "/launch.php" {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
	}
	data, err := json.Marshal(fields)
	if err != nil {
		return nil, errLink
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, d.origin+path, bytes.NewReader(data))
	if err != nil {
		return nil, errEndpoint
	}
	req.Header.Set("X-KienzleDoku-Connect", dpProtocol)
	req.Header.Set("Content-Type", "application/json")
	res, err := d.client.Do(req)
	if err != nil {
		if errors.Is(err, errPinMismatch) {
			return nil, errPinMismatch
		}
		return nil, failed
	}
	defer res.Body.Close()
	// Apache may deny a management request before PHP runs, with an HTML 403.
	// Keep the response private and never diagnose a patient launch as an IP rule.
	deniedManagement := res.StatusCode == http.StatusForbidden && (path == "/devices.php" || path == "/pairing.php")
	if deniedManagement {
		failed = errors.New("Zugriff auf die iPad-Verwaltung abgelehnt. Falls der Server den Zugriff beschränkt, prüfen Sie, ob die IP-Adresse oder das Netz dieses Mac zugelassen ist.")
	}
	var result dpResponse
	body, err := io.ReadAll(io.LimitReader(res.Body, limit+1))
	if err != nil || int64(len(body)) > limit || !utf8.Valid(body) || json.Unmarshal(body, &result) != nil {
		return nil, failed
	}
	if res.StatusCode == status && result.OK && result.Code == "" {
		return &result, nil
	}
	if res.StatusCode < 400 || result.OK {
		return nil, failed
	}
	switch result.Code {
	case "BUSY":
		return nil, errDPBusy
	case "STALE":
		if path == "/pairing.php" {
			return nil, errDPCode
		}
		return nil, errDPStale
	case "TABLET":
		return nil, errDPGone
	case "DUPLICATE":
		return nil, errors.New("Name oder Nummer bereits vergeben. Bitte die iPad-Liste prüfen.")
	case "LIMIT":
		return nil, errors.New("Keine freie Gerätenummer verfügbar.")
	case "OFFLINE":
		return nil, errors.New("Das ausgewählte iPad ist nicht bereit. Bitte die Bildanzeige öffnen.")
	case "FHIR_ORIGIN":
		return nil, errors.New("T2med-Aufrufadresse in Connect auf dem Datenpflege-Server prüfen.")
	case "LEGACY_FILES":
		return nil, errDeviceFormat
	case "AUTH":
		if deniedManagement {
			return nil, failed
		}
		return nil, errors.New("Datenpflege hat die Anfrage abgelehnt. Zugriff und Serverversion prüfen.")
	}
	return nil, failed
}

func (d *dpClient) list(ctx context.Context) ([]practiceDevice, error) {
	result, err := d.post(ctx, "/devices.php", map[string]any{"action": "list"})
	if err != nil {
		return nil, err
	}
	if result.Devices == nil || len(result.Devices) > 999 {
		return nil, errDPList
	}
	ids, nums := map[string]bool{}, map[int]bool{}
	for _, v := range result.Devices {
		if !v.valid() || ids[v.Tablet] || nums[v.Number] {
			return nil, errDPList
		}
		ids[v.Tablet], nums[v.Number] = true, true
	}
	return result.Devices, nil
}

func (d *dpClient) pairing(ctx context.Context, tablet, action, ticket string) (*dpResponse, error) {
	fields := map[string]any{"tablet": tablet, "action": action}
	if ticket != "" {
		fields["ticket"] = ticket
	}
	result, err := d.post(ctx, "/pairing.php", fields)
	if err != nil {
		return nil, err
	}
	if result.Paired == nil {
		return nil, errors.New("Der Kopplungsstatus fehlt. Datenpflege-Server prüfen.")
	}
	return result, nil
}

// A legacy alias (including a deleted one) owns its number. Only unassigned
// numbers are interpreted in the shared directory. Never pick by list order.
func (m moduleConfig) selectTablet(devices []practiceDevice, number string) (practiceDevice, error) {
	var zero practiceDevice
	if err := m.checkDevices(); err != nil {
		return zero, err
	}
	var id string
	if number == "" {
		id, number = m.DefaultTablet, m.DefaultDevice
		if id == "" && number == "" {
			if len(devices) == 1 && len(m.Devices) == 0 {
				return devices[0], nil
			}
			return zero, errors.New("Bitte in Connect ein Standardgerät auswählen oder die Gerätenummer in T2med angeben.")
		}
	}
	if number != "" {
		for _, v := range m.Devices {
			if number == v.Number {
				id = v.Tablet
				break
			}
		}
	}
	for _, v := range devices {
		if id != "" && v.Tablet == id || id == "" && strconv.Itoa(v.Number) == number {
			return v, nil
		}
	}
	return zero, errDPGone
}

func launchDatenpflege(c config, a activation, open func(string) error) error {
	d, err := newDPClient(c)
	if err != nil {
		return err
	}
	ctx := context.Background()
	devices, err := d.list(ctx)
	if err != nil {
		return err
	}
	m := c.Modules["datenpflege"]
	device, err := m.selectTablet(devices, a.fields["geraet"])
	if err != nil {
		return err
	}
	check, err := d.pairing(ctx, device.Tablet, "status", "")
	if err != nil {
		return err
	}
	if !*device.Paired || !*check.Paired {
		return serveSettings(m.configPath, nil, open, &pairScope{revision: m.configRevision, device: device})
	}
	_, err = d.post(ctx, "/launch.php", map[string]any{"tablet": device.Tablet,
		"kontextId": a.fields["kontextId"], "fhirBasisUrl": a.fields["fhirBasisUrl"], "oAuthToken": a.fields["oAuthToken"]})
	return err
}
