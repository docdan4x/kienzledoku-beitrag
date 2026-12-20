package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"sync"
	"time"
)

// A review is scoped to this settings session, endpoint and configuration
// revision. Never trust a certificate or fingerprint supplied by the UI.
type review struct {
	token, revision, endpoint, ca, sha string
	until                              time.Time
}
type reviewStore struct {
	mu       sync.Mutex
	byModule map[string]review
}
type approval struct {
	Module string `json:"module"`
	Review string `json:"review"`
}
type settingsAction struct {
	Role      string     `json:"role"`
	Config    config     `json:"config"`
	Revision  string     `json:"revision"`
	Module    string     `json:"module"`
	Approvals []approval `json:"approvals"`
	Address   string     `json:"address"`
	SHA256    string     `json:"sha256"`
}

var errReview = errors.New("Die Zertifikatsprüfung ist nicht mehr aktuell. Bitte Verbindung erneut prüfen.")

func inspect(ctx context.Context, id string, c config) []certificateReport {
	if id != "t2med" {
		return []certificateReport{inspectCertificate(ctx, id, c)}
	}
	// Even if one port is unavailable, the other result remains useful.
	cdn := make(chan certificateReport, 1)
	go func() { cdn <- inspectCertificate(ctx, "cdn", c) }()
	return []certificateReport{inspectCertificate(ctx, "t2med", c), <-cdn}
}

func (s settingsHandler) preview(ctx context.Context, a settingsAction) ([]certificateReport, error) {
	current, err := readSnapshot(s.path)
	if err != nil {
		return nil, err
	}
	if a.Revision != current.Revision {
		return nil, errConflict
	}
	a.Config.pins = current.Config.pins
	reports := inspect(ctx, a.Module, a.Config)
	s.reviews.mu.Lock()
	defer s.reviews.mu.Unlock()
	for i, r := range reports {
		delete(s.reviews.byModule, r.Module)
		if !r.CanPin {
			continue
		}
		ep, err := a.Config.endpoint(r.Module)
		if err != nil {
			return nil, err
		}
		var key [32]byte
		if _, err := rand.Read(key[:]); err != nil {
			return nil, errReview
		}
		nonce := base64.RawURLEncoding.EncodeToString(key[:])
		s.reviews.byModule[r.Module] = review{nonce, current.Revision, ep.address, ep.ca, r.SHA256, time.Now().Add(5 * time.Minute)}
		reports[i].Review = nonce
	}
	return reports, nil
}

func (s settingsHandler) consume(a settingsAction) (map[string]review, error) {
	s.reviews.mu.Lock()
	defer s.reviews.mu.Unlock()
	if len(a.Approvals) < 1 || len(a.Approvals) > 2 {
		return nil, errReview
	}
	wanted := map[string]review{}
	for _, v := range a.Approvals {
		item, ok := s.reviews.byModule[v.Module]
		ep, err := a.Config.endpoint(v.Module)
		if !ok || err != nil || item.token != v.Review || item.revision != a.Revision || time.Now().After(item.until) || ep.address != item.endpoint || ep.ca != item.ca {
			return nil, errReview
		}
		wanted[v.Module] = item
	}
	if len(wanted) != len(a.Approvals) {
		return nil, errReview
	}
	if len(wanted) == 2 {
		fhir, f := wanted["t2med"]
		cdn, d := wanted["cdn"]
		if !f || !d || fhir.sha != cdn.sha {
			return nil, errors.New("Gemeinsame Freigabe nur für identische FHIR- und CDN-Zertifikate.")
		}
	}
	for id := range wanted {
		delete(s.reviews.byModule, id)
	}
	return wanted, nil
}

func (s settingsHandler) approve(ctx context.Context, a settingsAction) (snapshot, error) {
	var empty snapshot
	wanted, err := s.consume(a)
	if err != nil {
		return empty, err
	}
	id := a.Approvals[0].Module
	if len(wanted) == 2 {
		id = "t2med"
	}
	var reports []certificateReport
	if len(wanted) == 2 {
		reports = inspect(ctx, id, a.Config)
	} else {
		reports = []certificateReport{inspectCertificate(ctx, id, a.Config)}
	}
	for _, r := range reports {
		if r.Error != "" || !r.CanPin || wanted[r.Module].sha != r.SHA256 {
			return empty, errReview
		}
	}
	if ctx.Err() != nil {
		return empty, errReview
	}
	return updateConfig(s.path, a.Revision, a.Config, func(pins map[string]certificatePin) error {
		now := time.Now().UTC()
		for _, r := range reports {
			if now.Before(r.NotBefore) || !now.Before(r.NotAfter) {
				return errPinInvalid
			}
			pins[r.Address] = certificatePin{r.SHA256, base64.StdEncoding.EncodeToString(r.raw), now}
		}
		return nil
	})
}
func (s settingsHandler) revoke(a settingsAction) (snapshot, error) {
	current, err := readSnapshot(s.path)
	if err != nil {
		return snapshot{}, err
	}
	return updateConfig(s.path, a.Revision, current.Config, func(pins map[string]certificatePin) error {
		pin, ok := pins[a.Address]
		if !ok || pin.SHA256 != a.SHA256 {
			return errConflict
		}
		delete(pins, a.Address)
		return nil
	})
}
