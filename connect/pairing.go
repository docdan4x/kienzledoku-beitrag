package main

import (
	"crypto/rand"
	"encoding/base64"
	"net/http"
	"regexp"
	"sync"

	"github.com/skip2/go-qrcode"
)

// A T2med-launched dialog is bound to the exact tablet selected before the
// browser opened. It never has access to the settings or the practice list.
type pairScope struct {
	revision string
	device   practiceDevice
}

// Keep the upstream ticket out of the browser. The short-lived local handle
// separates overlapping dialogs so an old one cannot cancel a newer code.
type pairSession struct {
	mu                                      sync.Mutex
	handle, ticket, tablet, revision, label string
}

var pairTicket = regexp.MustCompile("^[0-9a-f]{32}$")
var pairPIN = regexp.MustCompile("^[0-9]{6}$")

func (s settingsHandler) pairing(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) { reply(w, code, map[string]string{"error": msg}) }
	var a struct{ Tablet, Revision, Action, Dialog, Number string }
	if !strictJSON(r.Body, &a) || !((a.Action == "start" && a.Dialog == "") ||
		((a.Action == "renew" || a.Action == "cancel" || a.Action == "status") && a.Dialog != "")) {
		fail(400, "Ungültige Kopplungsanfrage.")
		return
	}
	if a.Number != "" {
		fail(403, "Kopplung nur für die gewählte Gerätekennung möglich.")
		return
	}
	if s.pairOnly != nil {
		if a.Tablet != "" || a.Revision != "" {
			fail(403, "Unerlaubte Geräteauswahl.")
			return
		}
		a.Tablet, a.Revision = s.pairOnly.device.Tablet, s.pairOnly.revision
	}
	if !deviceName.MatchString(a.Tablet) {
		fail(400, "Ungültige iPad-Kennung.")
		return
	}
	p := s.pair
	p.mu.Lock()
	defer p.mu.Unlock()
	d, err := s.dpForRevision(a.Revision)
	if err != nil {
		dpFailure(w, err)
		return
	}
	var ticket, label string
	if a.Action == "start" {
		if s.pairOnly != nil {
			label = s.pairOnly.device.Label
		} else {
			devices, err := d.list(r.Context())
			if err != nil {
				dpFailure(w, err)
				return
			}
			found := false
			for _, v := range devices {
				if v.Tablet == a.Tablet {
					label, found = v.Label, true
					break
				}
			}
			if !found {
				dpFailure(w, errDPGone)
				return
			}
		}
	} else {
		if p.handle != a.Dialog || p.revision != a.Revision || p.tablet != a.Tablet {
			dpFailure(w, errDPCode)
			return
		}
		ticket, label = p.ticket, p.label
	}
	result, err := d.pairing(r.Context(), a.Tablet, a.Action, ticket)
	if err != nil {
		dpFailure(w, err)
		return
	}
	out := map[string]any{"paired": *result.Paired, "stale": result.Stale, "tablet": a.Tablet, "label": label}
	if *result.Paired || a.Action == "cancel" {
		p.handle, p.ticket = "", ""
	} else if a.Action == "start" || a.Action == "renew" {
		if !pairTicket.MatchString(result.Ticket) || !pairPIN.MatchString(result.Pin) || result.Expires <= 0 || result.Stale {
			fail(502, "Kopplungsdaten unvollständig.")
			return
		}
		link := d.origin + "/pair.php?tablet=" + a.Tablet
		qr, err := qrcode.Encode(link, qrcode.Medium, 360)
		var id [18]byte
		_, randErr := rand.Read(id[:])
		if err != nil || randErr != nil {
			fail(422, "QR-Code konnte nicht erstellt werden.")
			return
		}
		p.handle, p.ticket = base64.RawURLEncoding.EncodeToString(id[:]), result.Ticket
		p.tablet, p.revision, p.label = a.Tablet, a.Revision, label
		out["url"], out["qr"] = link, "data:image/png;base64,"+base64.StdEncoding.EncodeToString(qr)
		out["dialog"], out["pin"], out["expires"] = p.handle, result.Pin, result.Expires
	}
	reply(w, 200, out)
}
