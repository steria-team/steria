package citymap

import (
	"context"
	"errors"
	"os"
	"sort"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// One fixed, owner-approved experiment. Never move this deadline from env or
// a request; a new experiment requires a separately reviewed definition.
var nightDeadline = time.Date(2026, 12, 30, 21, 10, 0, 0, time.UTC)

func NightExperimentDeadline() time.Time { return nightDeadline }

// OrdinaryPaidPaused prevents a new, unaccounted paid job from bypassing the
// exclusive, explicitly budgeted experiment window. It does not depend on
// the ledger being readable or on its stop state; cached/free work remains
// available and ordinary paid admission resumes at the unchanged deadline.
func OrdinaryPaidPaused(now time.Time) bool {
	return nightConfigured() && now.UTC().Before(nightDeadline)
}

const nightSearchLimit = 480000
const nightDrawingLimit = 120000
const nightTextReserve = 4000
const nightPhotoReserve = 1000
const nightApproxReserve = 5000
const nightGeometryReserve = 110000

type NightAttempt struct {
	City       string    `json:"city"`
	FeatureID  string    `json:"feature_id"`
	Kind       string    `json:"kind"`
	Reserved   int       `json:"reserved_milli_rub"`
	Status     string    `json:"status"`
	StartedAt  time.Time `json:"started_at"`
	FinishedAt time.Time `json:"finished_at,omitzero"`
	TraceRunID string    `json:"trace_run_id,omitempty"`
	Reason     string    `json:"reason,omitempty"`
}
type NightProgress struct {
	Enabled         bool                    `json:"enabled"`
	Deadline        time.Time               `json:"deadline"`
	SearchReserved  int                     `json:"search_reserved_milli_rub"`
	DrawingReserved int                     `json:"drawing_reserved_milli_rub"`
	SearchLimit     int                     `json:"search_limit_milli_rub"`
	DrawingLimit    int                     `json:"drawing_limit_milli_rub"`
	RequestReason   string                  `json:"request_reason,omitempty"`
	StoppedReason   string                  `json:"stopped_reason,omitempty"`
	Busy            bool                    `json:"busy"`
	Attempts        map[string]NightAttempt `json:"attempts"`
	Cohort          []string                `json:"cohort"`
	Batch           *NightBatch             `json:"batch,omitempty"`
}

func nightConfigured() bool                 { return os.Getenv("MAP_NIGHT_EXPERIMENT_ENABLED") == "true" }
func nightKey(city, id, kind string) string { return key(city, id) + "/" + kind }
func nightDrawingKind(kind string) bool     { return kind == "approximate" || kind == "geometry" }
func nightCost(kind string) int {
	switch kind {
	case "strict", "balanced", "expanded":
		return nightTextReserve
	case "photo":
		return nightPhotoReserve
	case "approximate":
		return nightApproxReserve
	case "geometry":
		return nightGeometryReserve
	default:
		return 0
	}
}
func (r *Research) nightTotalsLocked() (search, drawing int, busy bool) {
	// Include all old Moscow reservations; don't reset or refund them.
	search = max(3000, r.moscowReservedMilliRub())
	for _, a := range r.db.NightAttempts {
		if nightDrawingKind(a.Kind) {
			drawing += a.Reserved
		} else {
			search += a.Reserved
		}
		busy = busy || a.Status == "reserved"
	}
	return
}
func (r *Research) nightCheckLocked(city, id, kind string) string {
	if !nightConfigured() {
		return "night_disabled"
	}
	if !r.now().UTC().Before(nightDeadline) {
		return "night_deadline"
	}
	if r.db.NightStoppedReason != "" {
		return "night_stopped"
	}
	if !nightAllowed(city, id, kind) || nightCost(kind) == 0 {
		return "night_not_in_cohort"
	}
	if _, exists := r.db.NightAttempts[nightKey(city, id, kind)]; exists {
		return "night_already_reserved"
	}
	// Prior Samui pilot did not durably reserve mode independently. Avoid
	// inadvertently replaying a charged mode after the canonical record changes.
	if city == "samui" && nightCost(kind) == nightTextReserve && r.db.PilotReservations[key(city, id)] {
		return "night_already_reserved"
	}
	// Prior strict Moscow reservation is already accounted for and cannot be replayed.
	if city == "msk" && kind == "strict" && r.db.MoscowReservations[key(city, id)] || kind == "photo" && r.db.MoscowPhotoReservations[photoKey(city, id)] {
		return "night_already_reserved"
	}
	search, drawing, busy := r.nightTotalsLocked()
	if busy || len(r.slots) > 0 {
		return "night_busy"
	}
	if nightDrawingKind(kind) {
		drawing += nightCost(kind)
	} else {
		search += nightCost(kind)
	}
	if search > nightSearchLimit || drawing > nightDrawingLimit {
		return "night_budget"
	}
	return ""
}
func (r *Research) nightReserveLocked(city, id, kind, trace string) {
	if r.db.NightAttempts == nil {
		r.db.NightAttempts = map[string]NightAttempt{}
	}
	r.db.NightAttempts[nightKey(city, id, kind)] = NightAttempt{City: city, FeatureID: id, Kind: kind, Reserved: nightCost(kind), Status: "reserved", StartedAt: r.now().UTC(), TraceRunID: trace}
}
func (r *Research) nightFinishLocked(city, id, kind, status string, failed bool) {
	k := nightKey(city, id, kind)
	a, ok := r.db.NightAttempts[k]
	if !ok || a.Status != "reserved" {
		return
	}
	a.Status = status
	a.FinishedAt = r.now().UTC()
	if failed {
		a.Reason = "provider_or_storage_failure"
		r.db.NightStoppedReason = a.Reason
	}
	r.db.NightAttempts[k] = a
}
func (r *Research) recoverNightLocked() {
	if b := r.db.NightBatch; b != nil && b.Status == "running" {
		b.Status = "interrupted_unknown"
		b.Reason = "interrupted_unknown"
		b.FinishedAt = r.now().UTC()
		r.db.NightStoppedReason = "interrupted_unknown"
	}
	for k, a := range r.db.NightAttempts {
		if k != nightKey(a.City, a.FeatureID, a.Kind) || !nightAllowed(a.City, a.FeatureID, a.Kind) || a.Reserved != nightCost(a.Kind) || a.Reserved <= 0 {
			r.db.NightStoppedReason = "invalid_night_ledger"
		}
		if a.Status == "reserved" {
			a.Status = "interrupted_unknown"
			a.Reason = "interrupted_unknown"
			a.FinishedAt = r.now().UTC()
			r.db.NightAttempts[k] = a
			r.db.NightStoppedReason = "interrupted_unknown"
		}
	}
}
func (m *Map) NightProgress() NightProgress {
	out := NightProgress{Deadline: nightDeadline, SearchLimit: nightSearchLimit, DrawingLimit: nightDrawingLimit, Attempts: map[string]NightAttempt{}}
	r := m.research
	if r == nil {
		return out
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out.SearchReserved, out.DrawingReserved, out.Busy = r.nightTotalsLocked()
	out.StoppedReason = r.db.NightStoppedReason
	if !r.now().UTC().Before(nightDeadline) && out.StoppedReason == "" {
		out.StoppedReason = "night_deadline"
	}
	out.Enabled = nightConfigured() && out.StoppedReason == ""
	for k, a := range r.db.NightAttempts {
		out.Attempts[k] = a
	}
	if r.db.NightBatch != nil {
		b := *r.db.NightBatch
		b.Items = append([]NightBatchItem(nil), b.Items...)
		out.Batch = &b
		out.Busy = out.Busy || b.Status == "running"
	}
	for k := range nightCohort {
		out.Cohort = append(out.Cohort, k)
	}
	sort.Strings(out.Cohort)
	return out
}
func nightStatus(reason string) int {
	switch reason {
	case "night_not_in_cohort":
		return 403
	case "night_disabled", "night_deadline", "night_stopped":
		return 503
	default:
		return 429
	}
}
func (m *Map) nightIdentity(city, id string, d Detail) (ResearchRequest, *OSMIdentity, string) {
	if city == "msk" {
		req, reason := m.moscowIdentity(d)
		return req, nil, reason
	}
	if city != "samui" || m.reviewedSiteLabelUnresolved(city, id) {
		return ResearchRequest{}, nil, "site_identity_label_unresolved"
	}
	a, ok := m.managedAnchor(city, id)
	if !ok || genericManagedName(a.Name) || anonymousOSMName(a.Name) || (a.Scope != "building" && a.Scope != "site") {
		return ResearchRequest{}, nil, "unidentified_building"
	}
	req := ResearchRequest{City: city, ID: id, Name: a.Name, Address: a.Address, Lat: d.Lat, Lon: d.Lon, Managed: true, Scope: a.Scope, AnchorID: a.SourceID, SkipPhoto: true, RetrievalIdentity: &RetrievalIdentity{Name: a.Name, Address: a.Address, Locality: a.Locality, Scope: a.Scope, Aliases: append([]string(nil), a.Aliases...)}}
	return req, a, ""
}
func (m *Map) StartNightResearch(city, id, user string, owner bool, accuracy string) (Detail, int, error) {
	return m.startNightResearch(city, id, user, owner, accuracy, "")
}
func (m *Map) startNightResearch(city, id, user string, owner bool, accuracy, batchID string) (Detail, int, error) {
	d, ok := m.EnrichedDetail(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	if !owner {
		return d, 403, nil
	}
	if accuracy != "strict" && accuracy != "balanced" && accuracy != "expanded" {
		d.Reason = "unsupported_research_accuracy"
		return d, 400, nil
	}
	r := m.research
	if r == nil || city == "msk" && !r.moscowEnabled || city == "samui" && !r.managedEnabled {
		d.Reason = "night_disabled"
		return d, 503, nil
	}
	req, anchor, reason := m.nightIdentity(city, id, d)
	if reason != "" {
		d.Reason = reason
		return d, 200, nil
	}
	req.NightExperiment = true
	req.Accuracy = accuracy
	req.Refresh = true
	req.SkipPhoto = true
	k := key(city, id)
	other := siteKey(city, id)
	if req.Scope == "site" {
		k, other = other, k
	}
	r.mu.Lock()
	if r.batchBlocksLocked(batchID) {
		r.mu.Unlock()
		d.Reason = "night_busy"
		return d, 429, nil
	}
	if reason = r.nightCheckLocked(city, id, accuracy); reason != "" {
		r.mu.Unlock()
		d.Reason = reason
		return d, nightStatus(reason), nil
	}
	old := r.db.Records[k]
	for _, recordKey := range []string{k, other, photoKey(city, id), purposeKey(city, id)} {
		if r.db.Records[recordKey].Status == "researching" {
			r.mu.Unlock()
			d.Reason = "busy"
			return d, 429, nil
		}
	}
	if len(r.db.Records) >= 50000 && old.Status == "" {
		r.mu.Unlock()
		d.Reason = "catalog_limit"
		return d, 503, nil
	}
	if old.AnchorID != "" && anchor != nil && (old.AnchorID != anchor.SourceID || old.AnchorVersion != anchor.SourceVersion) {
		r.mu.Unlock()
		d.Reason = "research_identity_changed"
		return d, 200, nil
	}
	// Never start work with less than the maximum allowed worker duration.
	if !r.now().UTC().Add(120 * time.Second).Before(nightDeadline) {
		r.mu.Unlock()
		d.Reason = "night_deadline"
		return d, 503, nil
	}
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		d.Reason = "busy"
		return d, 429, nil
	}
	pending := old
	pending.Status, pending.Stage, pending.Reason = "researching", "identification", ""
	pending.At = r.now().UTC()
	pending.Refresh = true
	pending.ManagedAttempted = true
	pending.ResearchAlgorithm = "managed"
	pending.ResearchAccuracy = accuracy
	pending.AlgorithmVersion = researchAlgorithmVersion
	pending.PhotoOnly = false
	if anchor != nil {
		pending.AnchorID = anchor.SourceID
		pending.AnchorVersion = anchor.SourceVersion
	}
	if city == "msk" { // fingerprint stable across night mode/refresh
		strictReq := req
		strictReq.NightExperiment = false
		strictReq.Refresh = false
		strictReq.Accuracy = "strict"
		pending.PhotoIdentity = photoIdentityFingerprint(strictReq)
	}
	req.Trace = r.traces.begin(req, pending.AlgorithmVersion, old.Info, photoStatusFor(old))
	pending.TraceRunID = req.Trace.ID()
	pending.TraceCommitted = false
	pending.TraceFinishedAt = time.Time{}
	pending.TraceErrorStage = ""
	r.db.Records[k] = pending
	r.nightReserveLocked(city, id, accuracy, pending.TraceRunID)
	if err := r.save(); err != nil {
		delete(r.db.NightAttempts, nightKey(city, id, accuracy))
		if old.Status == "" {
			delete(r.db.Records, k)
		} else {
			r.db.Records[k] = old
		}
		<-r.slots
		r.mu.Unlock()
		return d, 500, err
	}
	r.mu.Unlock()
	go r.run(k, req)
	d, _ = m.EnrichedDetail(city, id)
	return d, 202, nil
}
func (m *Map) StartNightPhoto(city, id, user string, owner bool) (Detail, int, error) {
	return m.startNightPhoto(city, id, user, owner, "")
}
func (m *Map) startNightPhoto(city, id, user string, owner bool, batchID string) (Detail, int, error) {
	if m.ownerLocalPhotos != nil && city == "msk" {
		m.ownerLocalPhotoAdmission.Lock()
		defer m.ownerLocalPhotoAdmission.Unlock()
	}
	d, ok := m.Detail(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	if !owner {
		return d, 403, nil
	}
	if h, ok := d.House.(houses.House); ok && h.Photo != nil && h.Photo.LocalContentID != "" {
		return d, 200, nil
	}
	r := m.research
	if r == nil || city != "msk" || !moscowPhotoPilotEnabled() {
		d.PhotoReason = "night_disabled"
		return d, 503, nil
	}
	req, reason := m.photoIdentity(d)
	if reason != "" {
		d.PhotoReason = reason
		return d, 200, nil
	}
	k := photoKey(city, id)
	r.mu.Lock()
	if r.batchBlocksLocked(batchID) {
		r.mu.Unlock()
		d.PhotoReason = "night_busy"
		return d, 429, nil
	}
	if reason = r.nightCheckLocked(city, id, "photo"); reason != "" {
		r.mu.Unlock()
		d.PhotoReason = reason
		return d, nightStatus(reason), nil
	}
	p := r.db.Records[k]
	fingerprint := photoIdentityFingerprint(req)
	if p.Status != "not_found" || p.Reason != "no_matching_licensed_photo" || p.PhotoIdentity != fingerprint || p.YandexPhotoAttempted || p.Photo != nil {
		r.mu.Unlock()
		d.PhotoReason = "night_free_photo_miss_required"
		return d, 409, nil
	}
	for _, other := range []string{key(city, id), siteKey(city, id), purposeKey(city, id)} {
		if r.db.Records[other].Status == "researching" {
			r.mu.Unlock()
			d.PhotoReason = "busy"
			return d, 429, nil
		}
	}
	if !r.now().UTC().Add(45 * time.Second).Before(nightDeadline) {
		r.mu.Unlock()
		d.PhotoReason = "night_deadline"
		return d, 503, nil
	}
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		d.PhotoReason = "busy"
		return d, 429, nil
	}
	if failure := r.commons.Availability(false); failure.Code != "" {
		<-r.slots
		r.mu.Unlock()
		d.PhotoReason = "commons_backoff"
		if !failure.RetryAt.IsZero() {
			d.PhotoRetryAt = &failure.RetryAt
		}
		return d, 429, nil
	}
	req.NightExperiment = true
	req.AllowYandexPhotoDiscovery = true
	req.YandexPhotoReserved = true
	req.YandexPhotoSkipFree = true
	pending := p
	pending.Status = "researching"
	pending.Stage = "photos"
	pending.Reason = ""
	pending.At = r.now().UTC()
	pending.YandexPhotoAttempted = true
	photoAttempt(&pending, "night_discovery")
	r.db.Records[k] = pending
	r.nightReserveLocked(city, id, "photo", "")
	if err := r.save(); err != nil {
		delete(r.db.NightAttempts, nightKey(city, id, "photo"))
		r.db.Records[k] = p
		<-r.slots
		r.mu.Unlock()
		return d, 500, err
	}
	r.mu.Unlock()
	go r.runExplicitPhoto(k, req, false)
	d, _ = m.Detail(city, id)
	return d, 202, nil
}

// ReserveNightDrawing is called only after a verified owner and explicit
// experiment variant have been established by the illustration service.
func (m *Map) ReserveNightDrawing(city, id, kind string) error {
	r := m.research
	if r == nil || kind != "approximate" && !(kind == "geometry" && city == "bangkok" && id == "bangkok-osm-way-231293478") {
		return errors.New("night_disabled")
	}
	if _, ok := m.Detail(city, id); !ok {
		return errors.New("night_not_in_cohort")
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.batchBlocksLocked("") {
		return errors.New("night_busy")
	}
	if reason := r.nightCheckLocked(city, id, kind); reason != "" {
		return errors.New(reason)
	}
	minimum := 120 * time.Second
	if kind == "geometry" {
		minimum = 16 * time.Minute
	}
	if !r.now().UTC().Add(minimum).Before(nightDeadline) {
		return errors.New("night_deadline")
	}
	r.nightReserveLocked(city, id, kind, "")
	if err := r.save(); err != nil {
		delete(r.db.NightAttempts, nightKey(city, id, kind))
		return err
	}
	return nil
}

// NightGeometryAvailability is read-only. Actual eligibility is rechecked
// atomically when the owner requests the one exact canary.
func (m *Map) NightGeometryAvailability() string {
	r := m.research
	if r == nil {
		return "night_disabled"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.batchBlocksLocked("") {
		return "night_busy"
	}
	if reason := r.nightCheckLocked("bangkok", "bangkok-osm-way-231293478", "geometry"); reason != "" {
		return reason
	}
	if !r.now().UTC().Add(16 * time.Minute).Before(nightDeadline) {
		return "night_deadline"
	}
	return ""
}

func (m *Map) FinishNightDrawing(city, id, kind string, success bool) {
	r := m.research
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	status := "completed"
	if !success {
		status = "failed"
	}
	r.nightFinishLocked(city, id, kind, status, !success)
	if r.save() != nil {
		r.db.NightStoppedReason = "storage_failure"
	}
}

// Terminal metadata could not be committed. Keep the original charge reserve,
// persist a precise stop reason, and never authorize any replay.
func (m *Map) FinishNightDrawingStorageFailure(city, id, kind string) {
	r := m.research
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	k := nightKey(city, id, kind)
	a, ok := r.db.NightAttempts[k]
	if !ok || a.Status != "reserved" || kind != "geometry" || !nightAllowed(city, id, kind) {
		return
	}
	r.nightFinishLocked(city, id, kind, "failed", true)
	a = r.db.NightAttempts[k]
	a.Reason = "storage_failure"
	r.db.NightAttempts[k] = a
	r.db.NightStoppedReason = "storage_failure"
	_ = r.save()
}

// A deadline is imposed at the paid worker boundary as well as reservation.
func nightWorkerContext(req ResearchRequest, limit time.Duration) (context.Context, context.CancelFunc) {
	if req.NightExperiment {
		return context.WithDeadline(context.Background(), minTime(time.Now().Add(limit), nightDeadline))
	}
	return context.WithTimeout(context.Background(), limit)
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func nightAllowed(city, id, kind string) bool {
	if kind == "geometry" {
		return city == "bangkok" && id == "bangkok-osm-way-231293478"
	}
	if nightDrawingKind(kind) {
		// Actual read-only exact landmark cases, not invented footprints.
		if city == "bangkok" && id == "bangkok-osm-way-231293478" {
			return true
		}
		if city == "msk" && id == "msk-osm-relation-3062892" {
			return true
		}
		if kind == "approximate" && city == "msk" {
			return nightCohort[city+"/"+id]
		}
		return false
	}
	if kind == "photo" && city != "msk" {
		return false
	}
	return nightCohort[city+"/"+id]
}

// Pinned exact recovered frozen IDs: no placeholders or sample substitution.
var nightCohort = map[string]bool{
	"msk/msk-osm-relation-5371132":   true,
	"msk/msk-osm-relation-7418774":   true,
	"msk/msk-osm-way-1265777061":     true,
	"msk/msk-osm-way-128945764":      true,
	"msk/msk-osm-way-1585593594":     true,
	"msk/msk-osm-way-242682019":      true,
	"msk/msk-osm-way-27990670":       true,
	"msk/msk-osm-way-28825334":       true,
	"msk/msk-osm-way-29033937":       true,
	"msk/msk-osm-way-30858316":       true,
	"msk/msk-osm-way-31543864":       true,
	"msk/msk-osm-way-370306028":      true,
	"msk/msk-osm-way-37214092":       true,
	"msk/msk-osm-way-373408377":      true,
	"msk/msk-osm-way-430623025":      true,
	"msk/msk-osm-way-430867885":      true,
	"msk/msk-osm-way-455503663":      true,
	"msk/msk-osm-way-45848078":       true,
	"msk/msk-osm-way-46525731":       true,
	"msk/msk-osm-way-486209100":      true,
	"msk/msk-osm-way-49494822":       true,
	"msk/msk-osm-way-51702115":       true,
	"msk/msk-osm-way-52392181":       true,
	"msk/msk-osm-way-52475408":       true,
	"msk/msk-osm-way-52609064":       true,
	"msk/msk-osm-way-539821102":      true,
	"msk/msk-osm-way-630244195":      true,
	"msk/msk-osm-way-650290185":      true,
	"msk/msk-osm-way-77005456":       true,
	"samui/samui-osm-way-1144600432": true,
	"samui/samui-osm-way-1144601301": true,
	"samui/samui-osm-way-1270650498": true,
	"samui/samui-osm-way-1374473958": true,
	"samui/samui-osm-way-1384138484": true,
	"samui/samui-osm-way-169729083":  true,
	"samui/samui-osm-way-169729164":  true,
	"samui/samui-osm-way-169779911":  true,
	"samui/samui-osm-way-169779953":  true,
	"samui/samui-osm-way-169779988":  true,
	"samui/samui-osm-way-179791386":  true,
	"samui/samui-osm-way-199281323":  true,
	"samui/samui-osm-way-201742899":  true,
	"samui/samui-osm-way-236534919":  true,
	"samui/samui-osm-way-242668516":  true,
	"samui/samui-osm-way-291067391":  true,
	"samui/samui-osm-way-462766101":  true,
	"samui/samui-osm-way-527550977":  true,
	"samui/samui-osm-way-528060872":  true,
	"samui/samui-osm-way-528312959":  true,
	"samui/samui-osm-way-528321351":  true,
	"samui/samui-osm-way-528378485":  true,
	"samui/samui-osm-way-528378498":  true,
	"samui/samui-osm-way-532567859":  true,
	"samui/samui-osm-way-532746442":  true,
	"samui/samui-osm-way-532746570":  true,
	"samui/samui-osm-way-533111017":  true,
	"samui/samui-osm-way-535136036":  true,
	"samui/samui-osm-way-545243745":  true,
	"samui/samui-osm-way-666648871":  true,
	"samui/samui-osm-way-767918868":  true,
}
