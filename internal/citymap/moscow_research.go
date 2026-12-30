package citymap

import (
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

var moscowHouseToken = regexp.MustCompile(`^[0-9]{1,4}(?:[/\-][0-9]{1,4})?[а-яёa-z]?$`)

func moscowNumberedAddress(s string) bool {
	words := strings.Fields(strings.ToLower(strings.NewReplacer(",", " ", ".", " ", ";", " ").Replace(s)))
	street, number := false, false
	for _, w := range words {
		if moscowHouseToken.MatchString(w) {
			number = true
			continue
		}
		switch w {
		case "москва", "moscow", "россия", "russia", "г", "город", "дом", "корпус", "корп", "к", "строение", "стр", "с", "building", "block", "unit", "house":
			continue
		}
		if strings.ContainsAny(w, "абвгдежзийклмнопрстуфхцчшщэюяabcdefghijklmnopqrstuvwxyz") {
			street = true
		}
	}
	return street && number && len(words) >= 2
}

// Moscow uses a separate, explicitly enabled managed pilot, not the Samui
// budget. A source-reported address identifies a building only when the
// immutable city's unique label index agrees.
func (m *Map) ConfigureMoscowResearch(enabled bool, limit int) {
	if m.research != nil {
		m.research.moscowEnabled = enabled && limit > 0 && limit <= 10
		m.research.moscowLimit = limit
	}
}
func (m *Map) moscowIdentity(d Detail) (ResearchRequest, string) {
	if pack := m.metro["msk"]; pack != nil {
		if f, ok := pack.byID(d.ID); ok {
			d = metroDetail("msk", f, pack.manifest.Snapshot)
		} else {
			return ResearchRequest{}, "unidentified_building"
		}
	}
	req, reason := m.photoIdentity(d)
	if reason != "" {
		return req, reason
	}
	if !moscowNumberedAddress(req.Address) {
		return req, "unidentified_building"
	}
	if d.Name == "" || houses.GenericBuildingLabel(req.Name) {
		req.Name = ""
	}
	// Require the address itself to be unique, not a POI name's uniqueness.
	if pack := m.metro["msk"]; pack != nil {
		if f, ok := pack.lookup(req.Address); !ok || f.ID != d.ID {
			return req, "ambiguous_building"
		}
	}
	req.City = "msk"
	req.Scope = "building"
	req.Managed = true
	req.Accuracy = "strict"
	req.PhotoOnly = false
	req.ExplicitPhoto = false
	req.SkipPhoto = true
	req.RetrievalIdentity = nil
	// This process never requests photos, so photo-only pinned source hints
	// cannot be repurposed as research evidence.
	req.PhotoSourceURL = ""
	req.PhotoSnapshot = ""
	return req, ""
}

func (m *Map) attachMoscowResearch(d Detail) Detail {
	if d.City != "msk" || m.research == nil {
		return d
	}
	r := m.research
	existing := r.read(d.City, d.ID)
	if !r.moscowEnabled && existing.Status == "" {
		return d
	}
	d.Reason = ""
	if existing.Status == "" && !moscowPilotAllowed(d.ID) {
		d.Reason = "moscow_not_in_pilot"
		return d
	}
	req, reason := m.moscowIdentity(d)
	if reason != "" {
		d.Reason = reason
		return d
	}
	rec := existing
	available := false
	d.ResearchRefreshAvailable = &available
	if rec.PhotoIdentity != "" && rec.PhotoIdentity != photoIdentityFingerprint(req) {
		d.Reason = "research_identity_changed"
		return d
	}
	h, ok := d.House.(houses.House)
	if !ok {
		return d
	}
	info := map[string]Fact{}
	for k, f := range h.ResearchInfo {
		info[k] = f
	}
	p := houses.Purpose{}
	if h.Purpose != nil {
		p = *h.Purpose
		p.Sources = append([]string(nil), p.Sources...)
	}
	// Imported facts remain intact. Canonical projection retains disagreements.
	for _, field := range houses.BuildingFieldNames {
		f, ok := rec.Info[field]
		if !ok || !f.IsVerified() || f.Value == "" || info[field].Value != "" {
			continue
		}
		info[field] = f
		value := f.Value
		switch field {
		case "name":
			if h.Name == "" {
				h.Name = value
			}
		case "address":
			if h.Address == "" {
				h.Address = value
			}
		case "architect":
			if h.Architect == nil {
				h.Architect = &value
			}
		case "years":
			if h.Years == nil {
				h.Years = &value
			}
		case "style":
			if h.Style == nil {
				h.Style = &value
			}
		case "purpose":
			if p.Now == "" {
				p.Now = value
				p.AI = true
				p.Sources = append(p.Sources, f.Source.URL)
			}
		case "original_purpose":
			if p.Was == "" {
				p.Was = value
				p.AI = true
				p.Sources = append(p.Sources, f.Source.URL)
			}
		}
		found := false
		for _, s := range d.Sources {
			if s.URL == f.Source.URL {
				found = true
			}
		}
		if !found {
			d.Sources = append(d.Sources, f.Source)
		}
	}
	if p.Now != "" || p.Was != "" {
		h.Purpose = &p
	}
	h.ResearchInfo = info
	h.ResearchSources = d.Sources
	d.Info = info
	d.House = h
	if rec.Status != "" {
		d.BuildingStatus = d.Status
		d.Status, d.Stage, d.Reason = rec.Status, rec.Stage, rec.Reason
		d.ResearchAlgorithm = "managed"
		d.ResearchAccuracy = rec.ResearchAccuracy
		if d.ResearchAccuracy == "" {
			d.ResearchAccuracy = "strict"
		}
		d.ResearchScope = "building"
		d.ResearchAlgorithmVersion = rec.AlgorithmVersion
	} else {
		r.mu.Lock()
		available = r.moscowEnabled && moscowPilotAllowed(d.ID) && !r.db.MoscowReservations[key(d.City, d.ID)] && len(r.db.MoscowReservations) < r.moscowLimit && r.moscowReservedMilliRub()+moscowFactReserveMilliRub <= moscowTotalReserveMilliRub
		r.mu.Unlock()
		d.ManagedRefreshAvailable = available
		d.ResearchRefreshAvailable = &available
		if !moscowPilotAllowed(d.ID) {
			d.Reason = "moscow_not_in_pilot"
		}
	}
	return d
}

func (m *Map) startMoscowResearch(city, id, user string, owner bool, algorithm, accuracy string) (Detail, int, error) {
	d, ok := m.Detail(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	if algorithm != "managed" {
		d.Reason = "moscow_managed_only"
		return d, 400, nil
	}
	if accuracy != "" && accuracy != "strict" {
		d.Reason = "unsupported_research_accuracy"
		return d, 400, nil
	}
	if !owner {
		d.Reason = "managed_retrieval_owner_only"
		return d, 403, nil
	}
	if m.research == nil || !m.research.moscowEnabled {
		d.Reason = "city_research_not_enabled"
		return d, 503, nil
	}
	if !moscowPilotAllowed(id) {
		d.Reason = "moscow_not_in_pilot"
		return d, 200, nil
	}
	req, reason := m.moscowIdentity(d)
	if reason != "" {
		d.Reason = reason
		return d, 200, nil
	}
	r := m.research
	k := key(city, id)
	r.mu.Lock()
	prior := r.db.Records[k]
	if prior.Status == "researching" {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 202, nil
	}
	if r.db.MoscowReservations[k] {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		d.Reason = "moscow_pilot_already_used"
		return d, 200, nil
	}
	if OrdinaryPaidPaused(r.now()) {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		d.Reason = "night_experiment_active"
		return d, 429, nil
	}
	if len(r.db.MoscowReservations) >= r.moscowLimit || r.moscowReservedMilliRub()+moscowFactReserveMilliRub > moscowTotalReserveMilliRub {
		r.mu.Unlock()
		d.Reason = "moscow_pilot_limit"
		return d, 429, nil
	}
	for _, other := range []string{photoKey(city, id), purposeKey(city, id), siteKey(city, id)} {
		if r.db.Records[other].Status == "researching" {
			r.mu.Unlock()
			d.Reason = "busy"
			return d, 429, nil
		}
	}
	if len(r.db.Records) >= 50000 && prior.Status == "" {
		r.mu.Unlock()
		d.Reason = "catalog_limit"
		return d, 503, nil
	}
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		d.Reason = "busy"
		return d, 429, nil
	}
	now := r.now().UTC()
	pending := prior
	pending.Status = "researching"
	pending.Stage = "identification"
	pending.Reason = ""
	pending.At = now
	pending.ManagedAttempted = true
	pending.ResearchAlgorithm = "managed"
	pending.ResearchAccuracy = "strict"
	pending.AlgorithmVersion = researchAlgorithmVersion
	pending.PhotoIdentity = photoIdentityFingerprint(req)
	req.Trace = r.traces.begin(req, pending.AlgorithmVersion, prior.Info, photoStatusFor(prior))
	pending.TraceRunID = req.Trace.ID()
	pending.TraceCommitted = false
	pending.TraceFinishedAt = time.Time{}
	r.db.Records[k] = pending
	r.db.MoscowReservations[k] = true
	if err := r.save(); err != nil {
		delete(r.db.MoscowReservations, k)
		if prior.Status == "" {
			delete(r.db.Records, k)
		} else {
			r.db.Records[k] = prior
		}
		req.Trace.Error("queued", "storage_failed")
		req.Trace.Finish("failed", prior.Info, photoStatusFor(prior))
		<-r.slots
		r.mu.Unlock()
		return d, 500, err
	}
	r.mu.Unlock()
	go r.run(k, req)
	d, _ = m.Detail(city, id)
	return d, 202, nil
}
