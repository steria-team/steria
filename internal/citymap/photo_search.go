package citymap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// Explicit photo requests use the same durable quota and worker pool as
// research, but never mutate existing building facts or site research.
func photoKey(city, id string) string { return "photo/" + key(city, id) }
func licensedCity(city string) bool   { return city == "samui" || MetroCity(city) }

func (m *Map) photoIdentity(d Detail) (ResearchRequest, string) {
	h, ok := d.House.(houses.House)
	if !ok || !licensedCity(d.City) {
		return ResearchRequest{}, "photo_search_disabled"
	}
	f, ok := m.Feature(d.City, d.ID)
	if !ok {
		return ResearchRequest{}, "unidentified_building"
	}
	if d.City == "msk" && f.Properties.DistrictID == MytishchiLocality {
		return ResearchRequest{}, "unsupported_locality"
	}
	return m.buildingIdentity(d, h, f)
}

// buildingIdentity has no locality check: photoIdentity and mytishchiIdentity
// apply the caller's locality policy before photo search, facts or drawings.
func (m *Map) buildingIdentity(d Detail, h houses.House, f *Feature) (ResearchRequest, string) {
	name, address := strings.TrimSpace(d.Name), strings.TrimSpace(d.Address)
	if MetroCity(d.City) {
		name, address = strings.TrimSpace(h.Name), strings.TrimSpace(h.Address)
	}
	if d.City == NYCCityID {
		// Historical designations alone do not prove a current numbered
		// street address. Require the unique, directly matched OTI point.
		a := h.ResearchInfo["address"]
		if a.Source.URL != nycAddressURL || a.Precision != "registered_address" || NYCNumericAddressKey(address) == "" {
			return ResearchRequest{}, "unidentified_building"
		}
		// OTI's map name has not been actively maintained. For photo
		// discovery use the exact address; include a name only from LPC.
		if h.ResearchInfo["name"].Source.URL != nycLandmarksURL {
			name = ""
		}
	}
	// A POI occupying a building is not necessarily the building itself.
	// Do not borrow a site name or aliases into photo matching.
	anchor, accepted := m.OSMIdentity(d.City, d.ID)
	if accepted && anchor.Scope == "site" && searchKey(name) == searchKey(anchor.Name) {
		name = ""
	}
	if genericManagedName(name) {
		name = ""
	}
	if !strings.ContainsAny(address, "0123456789") {
		address = ""
	}
	if accepted && anchor.Scope == "building" {
		if name == "" && !genericManagedName(anchor.Name) {
			name = anchor.Name
		}
		if address == "" && strings.ContainsAny(anchor.Address, "0123456789") {
			address = anchor.Address
		}
	}
	if name == "" && address == "" {
		return ResearchRequest{}, "unidentified_building"
	}
	if d.City == "samui" && !m.uniqueFeature(f) && !(accepted && anchor.Scope == "building") {
		return ResearchRequest{}, "ambiguous_building"
	}
	if MetroCity(d.City) {
		// Only a unique canonical source label identifies a footprint; the
		// separate site index cannot authorize an illustration.
		unique := false
		for _, label := range []string{name, address} {
			if label == "" {
				continue
			}
			if matched, ok := m.metro[d.City].lookup(label); ok && matched.ID == d.ID {
				unique = true
			}
		}
		if !unique {
			return ResearchRequest{}, "ambiguous_building"
		}
	}
	if d.City == NYCCityID {
		address = NYCNumericAddressKey(address)
	}
	req := ResearchRequest{City: d.City, ID: d.ID, Name: name, Address: address, Lat: d.Lat, Lon: d.Lon, PhotoOnly: true, ExplicitPhoto: true, Scope: "building"}
	// Pin the exact immutable source pack for the independently reviewed
	// landmark photo crosswalk. Other existing photo cache fingerprints
	// must not change merely because this new route exists.
	_, datedPin := FindMskDatedPhotoPin(d.ID)
	if datedPin || d.ID == "msk-osm-relation-3062892" || d.ID == "bangkok-osm-way-231293478" || d.City == NYCCityID {
		if pack := m.metro[d.City]; pack != nil {
			req.PhotoSourceURL, req.PhotoSnapshot = f.Properties.SourceURL, pack.manifest.Snapshot
			if datedPin {
				req.PhotoFootprintsSHA256 = pack.manifest.FootprintsSHA256
			}
		}
	}
	if d.City == "msk" {
		if pack := m.metro[d.City]; pack != nil {
			req.PhotoCandidateTitle = matchedMskPhotoCandidate(f, pack.photoCandidates[d.ID])
		}
	}
	if accepted && anchor.Scope == "building" {
		req.RetrievalIdentity = &RetrievalIdentity{Name: anchor.Name, Address: anchor.Address, Locality: anchor.Locality, Scope: "building", Aliases: anchor.Aliases}
	}
	return req, ""
}

func photoIdentityFingerprint(req ResearchRequest) string {
	raw, _ := json.Marshal(req)
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

const autoPhotoDailyLimit = 30
const autoPhotoPerUser = 5
const autoPhotoInterval = 2 * time.Second

func photoRetryDelay(rec record) time.Duration {
	if rec.Status == "failed" || rec.Status == "partial" || rec.Status == "not_found" && rec.AutoPhotoAttempt {
		return 10 * time.Minute
	}
	if rec.Status == "not_found" {
		return 30 * 24 * time.Hour
	}
	return 0
}

// Publication is owner-only; card GET never adds a photo.
func autoPhotoEnabled() bool { return false }

func (m *Map) attachPhoto(d Detail) Detail {
	if !licensedCity(d.City) {
		return d
	}
	h, ok := d.House.(houses.House)
	if !ok {
		return d
	}
	available := false
	d.PhotoSearchAvailable = &available
	autoAvailable := false
	d.AutoPhotoAvailable = &autoAvailable
	yandexAvailable := false
	d.YandexPhotoSearchAvailable = &yandexAvailable
	if m.research == nil || !m.research.photoBackfill {
		if accepted, ok := m.attachAcceptedPhoto(d, h); ok {
			return accepted
		}
		if imported, ok := m.attachMskDatedPhoto(d, h, time.Now().UTC()); ok {
			return imported
		}
		if imported, ok := m.attachCuratedLandmarkPhoto(d, h, time.Now().UTC()); ok {
			return imported
		}
		if imported, ok := m.attachMytishchiReviewedPhoto(d, h); ok {
			return imported
		}
		return d
	}
	r := m.research
	rec := r.readKey(photoKey(d.City, d.ID))
	attempted := rec.Status != ""
	req, reason := m.photoIdentity(d)
	if rec.Status != "researching" && rec.PhotoIdentity != "" && (reason != "" || rec.PhotoIdentity != photoIdentityFingerprint(req)) {
		rec = record{}
	}
	if rec.Photo != nil && !reviewedPhotoCurrent(req, rec.Photo, r.now().UTC()) {
		// Stale reviewed file/license must be checked again only on an
		// explicit photo request, never on page load or GET.
		rec = record{}
	}
	if reason == "" {
		attachPhotoFailure(&d, rec)
	}
	if reason == "" && rec.Photo != nil && validLicensedPhoto(rec.Photo) && photoNear(d.Lat, d.Lon, rec.Photo) {
		p := rec.Photo
		h.Photo = housePhotoFromLicensed(h, p)
		d.PhotoStatus = "ready"
		d.Sources = append(d.Sources, Source{URL: p.Page, Title: photoCaptureTitle(p)})
		h.ResearchSources = d.Sources
		d.House = h
		return d
	}
	if h.Photo != nil {
		return d
	}
	if accepted, ok := m.attachAcceptedPhoto(d, h); ok {
		return accepted
	}
	if imported, ok := m.attachMskDatedPhoto(d, h, r.now().UTC()); ok {
		return imported
	}
	if imported, ok := m.attachCuratedLandmarkPhoto(d, h, r.now().UTC()); ok {
		return imported
	}
	if imported, ok := m.attachMytishchiReviewedPhoto(d, h); ok {
		return imported
	}
	if rec.Status == "researching" {
		d.PhotoStatus = "searching"
		d.PhotoStage = rec.Stage
		return d
	}
	if rec.Status != "" {
		d.PhotoReason = rec.Reason
		switch rec.Status {
		case "failed", "partial":
			d.PhotoStatus = "failed"
		default:
			d.PhotoStatus = "not_found"
		}
	}
	if reason != "" {
		d.PhotoReason = reason
		return d
	}
	if d.PhotoStatus == "searching" {
		return d
	}
	_, dated := FindMskDatedPhotoPin(d.ID)
	if !dated && d.City != NYCCityID && !attempted && d.PhotoStatus == "not_tried" && autoPhotoEnabled() {
		autoAvailable = true
	}
	delay := photoRetryDelay(rec)
	if delay > 0 && r.now().Sub(rec.At) < delay {
		next := rec.At.Add(delay).UTC()
		d.PhotoRetryAt = &next
	}
	if rec.Status == "" || delay > 0 && r.now().Sub(rec.At) >= delay {
		available = true
	}
	definitiveFreeMiss := rec.Status == "not_found" && rec.Reason == "no_matching_licensed_photo" && rec.PhotoIdentity == photoIdentityFingerprint(req) && !rec.YandexPhotoAttempted
	if (available || definitiveFreeMiss) && d.City == "msk" && moscowPilotAllowed(d.ID) && moscowPhotoPilotEnabled() && !rec.YandexPhotoAttempted {
		r.mu.Lock()
		yandexAvailable = !r.db.MoscowPhotoReservations[photoKey(d.City, d.ID)] && len(r.db.MoscowPhotoReservations) < 10 && r.moscowReservedMilliRub()+moscowPhotoReserveMilliRub <= moscowTotalReserveMilliRub
		r.mu.Unlock()
	}
	// Do not disable a ready photo or hide its provenance; only admission
	// for a new provider request is affected by the shared health gate.
	if failure := r.commons.Availability(true); failure.Code != "" {
		available = false
		autoAvailable = false
		yandexAvailable = false
		d.PhotoReason = "commons_backoff"
		if !failure.RetryAt.IsZero() && (d.PhotoRetryAt == nil || failure.RetryAt.After(*d.PhotoRetryAt)) {
			d.PhotoRetryAt = &failure.RetryAt
		}
	} else if failure := r.commons.Availability(false); failure.Code != "" {
		autoAvailable = false
		yandexAvailable = false
		if d.PhotoReason == "" {
			d.PhotoReason = "commons_manual_probe_required"
		}
	}
	return d
}

// StartPhoto requires explicit owner action, single-flight per building.
// Previously published photos remain readable independently of this gate.
func (m *Map) StartPhoto(city, id, user string, owner bool) (Detail, int, error) {
	return m.startPhoto(city, id, user, owner, false, false, false, nil)
}

// StartYandexPhoto is an explicit paid-discovery opt-in; ordinary manual
// and automatic photo search never authorize this separate pilot.
func (m *Map) StartYandexPhoto(city, id, user string, owner bool) (Detail, int, error) {
	return m.startPhoto(city, id, user, owner, false, true, false, nil)
}

// Legacy auto-photo requests are now read-only. An administrator must
// explicitly add or publish a photo; a card open cannot do that.
func (m *Map) StartAutomaticPhoto(city, id, user string) (Detail, int, error) {
	return m.startPhoto(city, id, user, false, true, false, false, nil)
}

// Only the admin entry orchestrator may use this path. It has the existing
// automatic single-attempt limits but never the legacy public auto route.
func (m *Map) StartAutomaticOwnerPhoto(city, id, user string, owner bool, completion func()) (Detail, int, error) {
	if owner && user != "" {
		_, status := m.AutomaticApproximateCandidate(city, id)
		if status != "photo_lookup_pending" {
			d, ok := m.Detail(city, id)
			if !ok {
				return d, 404, nil
			}
			if status == "photo_searching" {
				return d, 202, nil
			}
			return d, 200, nil
		}
	}
	return m.startPhoto(city, id, user, owner, true, false, true, completion)
}
func (m *Map) startPhoto(city, id, user string, owner, automatic, yandex, ownerEntry bool, completion func()) (Detail, int, error) {
	d, ok := m.Detail(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	// Authorization before any Commons health probe, reservation, worker
	// or mutation. Even a free source can otherwise publish a new photo.
	if (automatic && !ownerEntry) || !owner {
		off := false
		d.PhotoSearchAvailable = &off
		d.AutoPhotoAvailable = &off
		d.YandexPhotoSearchAvailable = &off
		if d.PhotoStatus != "ready" {
			d.PhotoReason = "owner_photo_required"
		}
		if automatic && !ownerEntry {
			return d, 200, nil
		}
		return d, 403, nil
	}
	if d.City == NYCCityID && ((automatic && !ownerEntry) || yandex) {
		d.PhotoReason = "photo_search_disabled"
		return d, 200, nil
	}
	if !licensedCity(d.City) || m.research == nil || !m.research.photoBackfill {
		d.PhotoReason = "photo_search_disabled"
		return d, 503, nil
	}
	if d.PhotoStatus != "ready" && d.PhotoStatus != "searching" {
		if failure := m.research.commons.Availability(!automatic && !yandex); failure.Code != "" {
			d.PhotoReason = "commons_backoff"
			if !failure.RetryAt.IsZero() && (d.PhotoRetryAt == nil || failure.RetryAt.After(*d.PhotoRetryAt)) {
				d.PhotoRetryAt = &failure.RetryAt
			}
			if automatic {
				return d, 200, nil
			}
			return d, 429, nil
		}
	}
	if d.PhotoStatus == "ready" || d.PhotoStatus == "searching" {
		if d.PhotoStatus == "searching" {
			return d, 202, nil
		}
		return d, 200, nil
	}
	if yandex && !owner {
		d.PhotoReason = "yandex_photo_pilot_unavailable"
		return d, 403, nil
	}
	if yandex && OrdinaryPaidPaused(m.research.now()) {
		d.PhotoReason = "night_experiment_active"
		return d, 429, nil
	}
	if yandex && (d.YandexPhotoSearchAvailable == nil || !*d.YandexPhotoSearchAvailable) {
		d.PhotoReason = "yandex_photo_pilot_unavailable"
		return d, 403, nil
	}

	if automatic && !ownerEntry && (!autoPhotoEnabled() || d.AutoPhotoAvailable == nil || !*d.AutoPhotoAvailable) {
		return d, 200, nil
	}
	if ownerEntry && d.PhotoStatus != "not_tried" {
		return d, 200, nil
	}
	if !yandex && (d.PhotoSearchAvailable == nil || !*d.PhotoSearchAvailable) {
		return d, 200, nil
	}
	req, reason := m.photoIdentity(d)
	if reason != "" {
		d.PhotoReason = reason
		return d, 200, nil
	}
	r := m.research
	k := photoKey(city, id)
	r.mu.Lock()
	prior := r.db.Records[k]
	if yandex && (prior.YandexPhotoAttempted || r.db.MoscowPhotoReservations[k] || len(r.db.MoscowPhotoReservations) >= 10 || r.moscowReservedMilliRub()+moscowPhotoReserveMilliRub > moscowTotalReserveMilliRub) {
		r.mu.Unlock()
		d.PhotoReason = "yandex_photo_pilot_unavailable"
		return d, 403, nil
	}
	fingerprint := photoIdentityFingerprint(req)
	stale := prior.PhotoIdentity != "" && prior.PhotoIdentity != fingerprint ||
		prior.Photo != nil && !reviewedPhotoCurrent(req, prior.Photo, r.now().UTC())
	definitiveFreeMiss := yandex && !stale && prior.Status == "not_found" && prior.Reason == "no_matching_licensed_photo" && prior.PhotoIdentity == fingerprint && !prior.YandexPhotoAttempted
	if prior.Status == "researching" {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 202, nil
	}
	now := r.now().UTC()
	if yandex && OrdinaryPaidPaused(now) {
		r.mu.Unlock()
		d.PhotoReason = "night_experiment_active"
		return d, 429, nil
	}
	if automatic {
		// No auto revalidation/retry, even after a stale fingerprint or cooldown.
		old := r.db.Records[key(city, id)]
		if prior.Status != "" || !prior.PhotoFailureAt.IsZero() || prior.PhotoAttemptCount > 0 || old.Photo != nil || !old.PhotoCheckedAt.IsZero() || !old.PhotoFailureAt.IsZero() {
			r.mu.Unlock()
			d, _ = m.Detail(city, id)
			return d, 200, nil
		}
	}
	if !stale && !definitiveFreeMiss && (prior.Photo != nil || photoRetryDelay(prior) > 0 && now.Sub(prior.At) < photoRetryDelay(prior)) {
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 200, nil
	}
	if r.db.Records[key(city, id)].Status == "researching" || r.db.Records[siteKey(city, id)].Status == "researching" || r.db.Records[purposeKey(city, id)].Status == "researching" {
		r.mu.Unlock()
		d.PhotoReason = "busy"
		return d, 429, nil
	}
	if automatic {
		if r.db.AutoPhotoDay != now.Format(time.DateOnly) {
			r.db.AutoPhotoDay = now.Format(time.DateOnly)
			r.db.AutoPhotoTotal = 0
			r.db.AutoPhotoUsers = map[string]int{}
		}
		if r.db.AutoPhotoUsers == nil {
			r.db.AutoPhotoUsers = map[string]int{}
		}
		if r.db.AutoPhotoTotal >= autoPhotoDailyLimit || r.db.AutoPhotoUsers[user] >= autoPhotoPerUser || !r.db.AutoPhotoLastAt.IsZero() && now.Sub(r.db.AutoPhotoLastAt) < autoPhotoInterval {
			r.mu.Unlock()
			d.PhotoReason = "auto_photo_limit"
			return d, 429, nil
		}
	} else {
		if r.db.Day != now.Format(time.DateOnly) {
			r.db.Day = now.Format(time.DateOnly)
			r.db.Total = 0
			r.db.OwnerTotal = 0
			r.db.Users = map[string]int{}
		}
		if !owner && (r.db.Total >= r.limit || r.db.Users[user] >= r.perUser) {
			r.mu.Unlock()
			d.PhotoReason = "daily_limit"
			return d, 429, nil
		}
	}
	if len(r.db.Records) >= 50000 && prior.Status == "" {
		r.mu.Unlock()
		d.PhotoReason = "catalog_limit"
		return d, 503, nil
	}
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		d.PhotoReason = "busy"
		return d, 429, nil
	}
	// Reserve at most one paid discovery attempt per exact object, only
	// through explicit owner authorization plus opt-in server flag. Reserve
	// durably before work; even unknown outcomes cannot replay paid search.
	req.AllowYandexPhotoDiscovery = yandex && !automatic && owner && d.City == "msk" && moscowPilotAllowed(d.ID) && moscowPhotoPilotEnabled() && !prior.YandexPhotoAttempted && !r.db.MoscowPhotoReservations[k] && len(r.db.MoscowPhotoReservations) < 10 && r.moscowReservedMilliRub()+moscowPhotoReserveMilliRub <= moscowTotalReserveMilliRub
	if req.AllowYandexPhotoDiscovery {
		r.db.MoscowPhotoReservations[k] = true
	}
	req.YandexPhotoReserved = prior.YandexPhotoAttempted || r.db.MoscowPhotoReservations[k]
	req.YandexPhotoSkipFree = req.AllowYandexPhotoDiscovery && definitiveFreeMiss
	historical := prior
	if stale {
		historical = record{}
	}
	pending := record{Status: "researching", Stage: "photos", PhotoOnly: true, At: now, PhotoIdentity: fingerprint, AutoPhotoAttempt: automatic, YandexPhotoAttempted: req.YandexPhotoReserved}
	copyPhotoDiagnostics(&pending, historical)
	if !stale && prior.PhotoIdentity == fingerprint && prior.PhotoReference.ValidDiscovery() {
		pending.PhotoReference = prior.PhotoReference
	}

	origin := "manual"
	if automatic {
		origin = "automatic"
	} else if req.AllowYandexPhotoDiscovery {
		origin = "paid_discovery"
	}
	photoAttempt(&pending, origin)
	r.db.Records[k] = pending
	lastAuto := r.db.AutoPhotoLastAt
	if automatic {
		r.db.AutoPhotoTotal++
		r.db.AutoPhotoUsers[user]++
		r.db.AutoPhotoLastAt = now
	} else if owner {
		r.db.OwnerTotal++
	} else {
		r.db.Total++
		r.db.Users[user]++
	}
	if err := r.save(); err != nil {
		if req.AllowYandexPhotoDiscovery {
			delete(r.db.MoscowPhotoReservations, k)
		}
		if prior.Status == "" {
			delete(r.db.Records, k)
		} else {
			r.db.Records[k] = prior
		}
		if automatic {
			r.db.AutoPhotoTotal--
			r.db.AutoPhotoUsers[user]--
			r.db.AutoPhotoLastAt = lastAuto
		} else if owner {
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
	go func() {
		r.runExplicitPhoto(k, req, automatic)
		if ownerEntry && completion != nil {
			completion()
		}
	}()
	d, _ = m.Detail(city, id)
	return d, 202, nil
}

func (r *Research) runExplicitPhoto(k string, req ResearchRequest, automatic bool) {
	defer func() { <-r.slots }()
	req.CommonsGate = r.commons
	req.PhotoOrigin = "manual"
	if automatic {
		req.PhotoOrigin = "automatic"
	} else if req.NightExperiment {
		req.PhotoOrigin = "night_discovery"
	} else if req.AllowYandexPhotoDiscovery {
		req.PhotoOrigin = "paid_discovery"
	}
	ctx, cancel := nightWorkerContext(req, 45*time.Second)
	defer cancel()
	res, err := r.researcher(ctx, req, func(stage string) {
		if stage == "photos" {
			r.setStage(k, stage)
		}
	})
	r.setStage(k, "saving")
	now := r.now().UTC()
	prior := r.readKey(k)
	rec := record{Status: "not_found", Stage: "done", Reason: "no_matching_licensed_photo", At: now, PhotoCheckedAt: now, PhotoIdentity: photoIdentityFingerprint(req), AutoPhotoAttempt: automatic, YandexPhotoAttempted: req.YandexPhotoReserved}
	copyPhotoDiagnostics(&rec, prior)
	rec.FreePhotoCompleted = res.PhotoAttempted && err == nil && res.PhotoFailure.Code == "" &&
		!req.AllowYandexPhotoDiscovery && !req.YandexPhotoReserved
	if prior.PhotoIdentity == rec.PhotoIdentity && prior.PhotoReference.ValidDiscovery() {
		rec.PhotoReference = prior.PhotoReference
	}
	if res.PhotoReference.ValidDiscovery() {
		rec.PhotoReference = res.PhotoReference
	}

	if err != nil {
		rec.Status = "failed"
		rec.Stage = "failed"
		rec.Reason = "photo_search_failed"
		failure := res.PhotoFailure
		if failure.Code == "" {
			failure = PhotoFailureFor(err)
		}
		setPhotoFailure(&rec, failure, now)
	}
	if err == nil && res.PhotoFailure.Code != "" {
		setPhotoFailure(&rec, res.PhotoFailure, now)
	}
	if err == nil && res.Photo != nil && validLicensedPhoto(res.Photo) && reviewedPhotoCurrent(req, res.Photo, now) && photoNear(req.Lat, req.Lon, res.Photo) {
		rec.Status = "known"
		rec.Reason = ""
		rec.Photo = res.Photo
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.db.Records[k] = rec
	if req.NightExperiment {
		r.nightFinishLocked(req.City, req.ID, "photo", rec.Status, err != nil || res.PhotoFailure.Code != "")
	}
	if err := r.save(); err != nil {
		if req.NightExperiment {
			r.db.NightStoppedReason = "storage_failure"
		}
		r.db.Records[k] = record{Status: "failed", Stage: "failed", Reason: "storage_failed", At: now, AutoPhotoAttempt: automatic}
		return
	}
	if rec.Photo != nil {
		id := houses.House{CityID: req.City, FeatureID: req.ID}.ID()
		if old, ok := r.photoIDs[id]; ok && old != key(req.City, req.ID) {
			r.photoIDs[id] = ""
		} else {
			r.photoIDs[id] = key(req.City, req.ID)
		}
	}
}

// Reviewed subject identity is distinct from camera position. Keep a bounded
// 30-day validity window for fresh file/license metadata; the next explicit
// request rechecks source, hash, authorship and license without any paid AI.
func reviewedPhotoCurrent(req ResearchRequest, p *LicensedPhoto, now time.Time) bool {
	if p == nil {
		return true
	}
	if p.Usage == houses.PhotoDisplayOnly && (p.CaptureDate != "" || p.IdentityBasis == "reviewed_exact_subject") {
		checked, e := time.Parse(time.RFC3339, p.CheckedAt)
		fresh := e == nil && !checked.After(now.Add(time.Minute)) && now.Sub(checked) <= 30*24*time.Hour
		pin, ok := FindMskDatedPhotoPin(req.ID)
		return fresh && ok && pin.Matches(req) && pin.MatchesPhoto(p)
	}
	if p.IdentityBasis != "reviewed_exact_subject" {
		return true
	}
	checked, err := time.Parse(time.RFC3339, p.CheckedAt)
	if err != nil || checked.After(now.Add(time.Minute)) || now.Sub(checked) > 30*24*time.Hour ||
		p.SubjectID != req.ID || req.Scope != "building" || p.CoordinateKind != "building_subject" || p.License != "CC BY 4.0" {
		return false
	}
	// Check the persisted subject/file pin against the exact current pack.
	// Keep in sync with pictures.reviewedExteriors; no generalized relaxation.
	switch req.ID {
	case "msk-osm-relation-3062892":
		return req.City == "msk" && req.PhotoSourceURL == "https://www.openstreetmap.org/relation/3062892" && req.PhotoSnapshot == "2026-12-29T00:11:00Z" &&
			p.SourceSHA1 == "9eae542c8d58e828a7233a77f257536c3ca3a27c" && p.Page == "https://commons.wikimedia.org/wiki/File:Moscow_Manege_-_2024.jpg" &&
			p.Source == "https://thumb.wikimedia.org/wikipedia/commons/thumb/7/7c/Moscow_Manege_-_2024.jpg/960px-Moscow_Manege_-_2024.jpg" && p.Author == "Юрий Д.К."
	case "bangkok-osm-way-231293478":
		return req.City == "bangkok" && req.PhotoSourceURL == "https://www.openstreetmap.org/way/231293478" && req.PhotoSnapshot == "2026-12-26T00:00:00Z" &&
			p.SourceSHA1 == "f3b64ac19e5d6ee25498d59de8bc52943c9d7c17" && p.Page == "https://commons.wikimedia.org/wiki/File:Bangkok_General_Post_Office_07.23.jpg" &&
			p.Source == "https://thumb.wikimedia.org/wikipedia/commons/thumb/f/f8/Bangkok_General_Post_Office_07.23.jpg/960px-Bangkok_General_Post_Office_07.23.jpg" && p.Author == "Supanut Arunoprayote"
	}
	return false
}
