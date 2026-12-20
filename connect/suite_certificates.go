package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"time"
)

// A terminal review never contains certificate bytes or private credentials.
// Apply fetches the actual leaf from the intended endpoint again.
type suitePin struct {
	Module   string
	Address  string
	SHA256   string
	Previous string
	Reviewed int64
}

func suiteCertificates(path string, in io.Reader, out io.Writer) error {
	var req suiteRequest
	b, err := io.ReadAll(io.LimitReader(in, 131073))
	if err != nil || len(b) > 131072 || !strictJSON(bytes.NewReader(b), &req) || len(req.Pins) > 0 || len(req.Changes) > 0 {
		return errReview
	}
	state, err := readSnapshot(path)
	if err != nil {
		return err
	}
	req.connection(&state.Config)
	if err = state.Config.validate(); err != nil {
		return err
	}
	reports := inspect(context.Background(), "t2med", state.Config)
	return json.NewEncoder(out).Encode(map[string]any{"reports": reports, "reviewed": time.Now().Unix(), "revision": state.Revision})
}

func (req suiteRequest) verifiedPins(cfg config) (map[string]certificatePin, error) {
	if len(req.Pins) == 0 || len(req.Pins) > 2 {
		return nil, errReview
	}
	result := make(map[string]certificatePin)
	for _, p := range req.Pins {
		if p.Module != "t2med" && p.Module != "cdn" {
			return nil, errReview
		}
		ep, err := cfg.endpoint(p.Module)
		if err != nil || ep.address != p.Address || p.Previous != cfg.pins[ep.address].SHA256 || p.SHA256 == "" {
			return nil, errReview
		}
		if _, ok := result[p.Address]; ok {
			return nil, errReview
		}
		r := inspectCertificate(context.Background(), p.Module, cfg)
		now := time.Now()
		if p.Reviewed > now.Unix() || now.Unix()-p.Reviewed > 300 || r.Error != "" || !r.CanPin || r.SHA256 != p.SHA256 || now.Before(r.NotBefore) || now.After(r.NotAfter) {
			return nil, errReview
		}
		result[ep.address] = certificatePin{r.SHA256, base64.StdEncoding.EncodeToString(r.raw), now.UTC()}
	}
	return result, nil
}
