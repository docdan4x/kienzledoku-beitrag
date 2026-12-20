package main

import (
	"errors"
	"net/http"
)

// Browser actions can only use the saved server and its current certificate
// policy. A pending form edit cannot send a mutation to a different origin.
func (s settingsHandler) dpForRevision(revision string) (*dpClient, error) {
	current, err := readSnapshot(s.path)
	if err != nil {
		return nil, err
	}
	if revision == "" || revision != current.Revision {
		return nil, errConflict
	}
	return newDPClient(current.Config)
}

func dpFailure(w http.ResponseWriter, err error) {
	status := http.StatusUnprocessableEntity
	if errors.Is(err, errConflict) || errors.Is(err, errDPStale) || errors.Is(err, errDPBusy) || errors.Is(err, errDPCode) {
		status = http.StatusConflict
	}
	reply(w, status, map[string]any{"error": err.Error(), "config_changed": errors.Is(err, errConflict)})
}

func (s settingsHandler) devices(w http.ResponseWriter, r *http.Request) {
	var a struct {
		Revision, Action, Label, Tablet, DeviceRevision string
		Number                                          *int
		Confirm                                         bool
	}
	invalid := func() {
		reply(w, 400, map[string]string{"error": "Ungültige iPad-Anfrage. Zum Löschen ist eine Bestätigung erforderlich."})
	}
	if !strictJSON(r.Body, &a) {
		invalid()
		return
	}
	d, err := s.dpForRevision(a.Revision)
	if err != nil {
		dpFailure(w, err)
		return
	}
	ctx := r.Context()
	switch a.Action {
	case "list":
		if a.Confirm || a.Tablet != "" || a.DeviceRevision != "" || a.Label != "" || a.Number != nil {
			invalid()
			return
		}
		devices, err := d.list(ctx)
		if err != nil {
			dpFailure(w, err)
			return
		}
		reply(w, 200, map[string]any{"devices": devices})
	case "add":
		if a.Confirm || a.Tablet != "" || a.DeviceRevision != "" || !validDeviceLabel(a.Label) || a.Number != nil && (*a.Number < 1 || *a.Number > 999) {
			reply(w, 400, map[string]string{"error": "Bitte einen Namen (1–60 Zeichen) und optional eine Nummer von 1 bis 999 angeben."})
			return
		}
		fields := map[string]any{"action": "add", "label": a.Label}
		if a.Number != nil {
			fields["number"] = *a.Number
		}
		result, err := d.post(ctx, "/devices.php", fields)
		if err != nil {
			dpFailure(w, err)
			return
		}
		device := result.Device
		if device == nil || !device.valid() || *device.Paired || device.Label != a.Label || (a.Number != nil && device.Number != *a.Number) {
			dpFailure(w, errDPList)
			return
		}
		reply(w, 200, map[string]any{"device": device})
	case "delete":
		if !a.Confirm || !deviceName.MatchString(a.Tablet) || !validDeviceRevision(a.DeviceRevision) || a.Label != "" || a.Number != nil {
			invalid()
			return
		}
		_, err := d.post(ctx, "/devices.php", map[string]any{"action": "delete", "tablet": a.Tablet, "revision": a.DeviceRevision, "confirm": true})
		if err != nil {
			dpFailure(w, err)
			return
		}
		reply(w, 200, map[string]bool{"ok": true})
	default:
		invalid()
	}
}
