package citymap

import (
	"context"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func purposeKey(city, id string) string { return "purpose/" + key(city, id) }

// Capability must be explicitly configured at startup; no new paid search is
// implied by installing a map pack or opening a building card.
func (m *Map) EnablePurposeSearch() {
	if m.research != nil && m.research.photoBackfill {
		m.research.purposeEnabled = true
	}
}

func (m *Map) attachPurpose(d Detail) Detail {
	if !licensedCity(d.City) {
		return d
	}
	h, ok := d.House.(houses.House)
	if !ok {
		return d
	}
	available := false
	d.PurposeSearchAvailable = &available
	if h.Purpose != nil && h.Purpose.Now != "" && h.Purpose.Was != "" {
		d.PurposeStatus = "ready"
		return d
	}
	d.PurposeStatus = "not_tried"
	if d.City == NYCCityID || m.research == nil || !m.research.purposeEnabled {
		return d
	}
	r := m.research
	rec := r.readKey(purposeKey(d.City, d.ID))
	req, reason := m.photoIdentity(d)
	req.PurposeOnly = true
	req.PhotoOnly = false
	req.ExplicitPhoto = false
	if rec.Status != "researching" && rec.PhotoIdentity != "" && (reason != "" || rec.PhotoIdentity != photoIdentityFingerprint(req)) {
		rec = record{}
	}
	if rec.Status == "researching" {
		d.PurposeStatus = "searching"
		d.PurposeStage = rec.Stage
		return d
	}
	if len(rec.Info) > 0 {
		// Copy before writing to avoid changing any immutable map pack record.
		info := map[string]Fact{}
		for k, v := range h.ResearchInfo {
			info[k] = v
		}
		p := houses.Purpose{}
		if h.Purpose != nil {
			p = *h.Purpose
			p.Sources = append([]string(nil), p.Sources...)
		}
		for _, field := range []string{"purpose", "original_purpose"} {
			f, ok := rec.Info[field]
			if !ok || !f.IsVerified() || f.Value == "" {
				continue
			}
			// Existing source-reported or verified data wins; this lookup only
			// fills an absent field. A conflicting source never overwrites it.
			if field == "purpose" && p.Now == "" {
				p.Now = f.Value
			} else if field == "original_purpose" && p.Was == "" {
				p.Was = f.Value
			} else {
				continue
			}
			info[field] = f
			p.AI = true
			exists := false
			for _, u := range p.Sources {
				if u == f.Source.URL {
					exists = true
				}
			}
			if !exists {
				p.Sources = append(p.Sources, f.Source.URL)
			}
			exists = false
			for _, s := range d.Sources {
				if s.URL == f.Source.URL {
					exists = true
				}
			}
			if !exists {
				d.Sources = append(d.Sources, f.Source)
			}
		}
		d.Info = info
		h.ResearchInfo = info
		h.ResearchSources = d.Sources
		h.Purpose = &p
		d.House = h
		d.PurposeStatus = "ready"
	}
	if rec.Status == "not_found" {
		d.PurposeStatus = "not_found"
		d.PurposeReason = rec.Reason
	}
	if rec.Status == "failed" || rec.Status == "partial" {
		d.PurposeStatus = "failed"
		d.PurposeReason = rec.Reason
	}
	if reason != "" {
		d.PurposeReason = reason
		return d
	}
	if h.Purpose != nil && h.Purpose.Now != "" && h.Purpose.Was != "" {
		d.PurposeStatus = "ready"
		return d
	}
	if d.City == "msk" && r.moscowPaidPilotEnabled() {
		return d
	}
	if rec.Status == "" || rec.Status == "not_found" && r.now().Sub(rec.At) >= 30*24*time.Hour || rec.Status == "failed" && r.now().Sub(rec.At) >= 10*time.Minute {
		available = true
	}
	return d
}

func (m *Map) StartPurpose(city, id, user string, owner bool) (Detail, int, error) {
	d, ok := m.Detail(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	if d.City == "msk" && m.research.moscowPaidPilotEnabled() {
		d.PurposeReason = "moscow_use_managed_research"
		return d, 503, nil
	}
	if !licensedCity(d.City) || d.City == NYCCityID || m.research == nil || !m.research.purposeEnabled {
		d.PurposeReason = "purpose_search_disabled"
		return d, 503, nil
	}
	if d.PurposeStatus == "searching" {
		return d, 202, nil
	}
	if d.PurposeSearchAvailable == nil || !*d.PurposeSearchAvailable {
		return d, 200, nil
	}
	req, reason := m.photoIdentity(d)
	if reason != "" {
		d.PurposeReason = reason
		return d, 200, nil
	}
	req.PhotoOnly = false
	req.ExplicitPhoto = false
	req.PurposeOnly = true
	k := purposeKey(city, id)
	r := m.research
	fingerprint := photoIdentityFingerprint(req)
	r.mu.Lock()
	prior := r.db.Records[k]
	now := r.now().UTC()
	if prior.Status == "researching" {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 202, nil
	}
	if prior.PhotoIdentity == fingerprint && (prior.Status == "known" || prior.Status == "not_found" && now.Sub(prior.At) < 30*24*time.Hour || prior.Status == "failed" && now.Sub(prior.At) < 10*time.Minute) {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 200, nil
	}
	for _, other := range []string{key(city, id), siteKey(city, id), photoKey(city, id)} {
		if r.db.Records[other].Status == "researching" {
			r.mu.Unlock()
			d.PurposeReason = "busy"
			return d, 429, nil
		}
	}
	if OrdinaryPaidPaused(now) {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		d.PurposeReason = "night_experiment_active"
		return d, 429, nil
	}
	if r.db.Day != now.Format(time.DateOnly) {
		r.db.Day = now.Format(time.DateOnly)
		r.db.Total = 0
		r.db.OwnerTotal = 0
		r.db.Users = map[string]int{}
	}
	if !owner && (r.db.Total >= r.limit || r.db.Users[user] >= r.perUser) {
		r.mu.Unlock()
		d.PurposeReason = "daily_limit"
		return d, 429, nil
	}
	if len(r.db.Records) >= 50000 && prior.Status == "" {
		r.mu.Unlock()
		d.PurposeReason = "catalog_limit"
		return d, 503, nil
	}
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		d.PurposeReason = "busy"
		return d, 429, nil
	}
	r.db.Records[k] = record{Status: "researching", Stage: "research", At: now, PhotoIdentity: fingerprint}
	if owner {
		r.db.OwnerTotal++
	} else {
		r.db.Total++
		r.db.Users[user]++
	}
	if err := r.save(); err != nil {
		if prior.Status == "" {
			delete(r.db.Records, k)
		} else {
			r.db.Records[k] = prior
		}
		if owner {
			r.db.OwnerTotal--
		} else {
			r.db.Total--
			r.db.Users[user]--
		}
		<-r.slots
		r.mu.Unlock()
		return d, 500, err
	}
	r.mu.Unlock()
	go r.runPurpose(k, req)
	d, _ = m.Detail(city, id)
	return d, 202, nil
}
func (r *Research) runPurpose(k string, req ResearchRequest) {
	defer func() { <-r.slots }()
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	result, err := r.researcher(ctx, req, func(stage string) {
		if stage == "research" || stage == "checking_sources" {
			r.setStage(k, stage)
		}
	})
	r.setStage(k, "saving")
	rec := record{Status: "not_found", Stage: "done", At: r.now().UTC(), PhotoIdentity: photoIdentityFingerprint(req), Reason: "no_verified_purpose"}
	if err != nil {
		rec.Status = "failed"
		rec.Stage = "failed"
		rec.Reason = "purpose_search_failed"
	}
	if err == nil {
		only := map[string][]Fact{}
		for _, field := range []string{"purpose", "original_purpose"} {
			for _, f := range result.Claims[field] {
				if f.IsVerified() {
					only[field] = append(only[field], f)
				}
			}
		}
		rec.FactClaims = houses.MergeBuildingClaims(only)
		for _, field := range []string{"purpose", "original_purpose"} {
			if f, ok := result.Facts[field]; ok && f.IsVerified() && strings.TrimSpace(f.Value) != "" && publicSourceURL(f.Source.URL) {
				if rec.Info == nil {
					rec.Info = map[string]Fact{}
				}
				rec.Info[field] = f
			}
		}
		if len(rec.Info) > 0 {
			rec.Status = "known"
			rec.Reason = ""
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.db.Records[k] = rec
	if e := r.save(); e != nil {
		r.db.Records[k] = record{Status: "failed", Stage: "failed", Reason: "storage_failed", At: r.now().UTC(), PhotoIdentity: photoIdentityFingerprint(req)}
	}
}
