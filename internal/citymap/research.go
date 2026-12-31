package citymap

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/steria-team/steria/internal/houses"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

type Source = houses.ResearchSource
type Fact = houses.ResearchFact
type Detail struct {
	BuildingFacts            map[string]houses.BuildingFact `json:"building_facts,omitempty"`
	ID                       string                         `json:"id"`
	City                     string                         `json:"city"`
	DistrictID               string                         `json:"district_id,omitempty"`
	Status                   string                         `json:"status"`
	Stage                    string                         `json:"stage,omitempty"`
	PurposeSearchAvailable   *bool                          `json:"purpose_search_available,omitempty"`
	PurposeStatus            string                         `json:"purpose_status,omitempty"`
	PurposeStage             string                         `json:"purpose_stage,omitempty"`
	PurposeReason            string                         `json:"purpose_reason,omitempty"`
	AutoPhotoAvailable       *bool                          `json:"auto_photo_available,omitempty"`
	PhotoSearchAvailable     *bool                          `json:"photo_search_available,omitempty"`
	PhotoStage               string                         `json:"photo_stage,omitempty"`
	PhotoRetryAt             *time.Time                     `json:"photo_retry_at,omitempty"`
	PhotoReason              string                         `json:"photo_reason,omitempty"`
	PhotoFailureCode         string                         `json:"photo_failure_code,omitempty"`
	PhotoFailureStatus       int                            `json:"photo_failure_status,omitempty"`
	PhotoFailureAt           *time.Time                     `json:"photo_failure_at,omitempty"`
	PhotoFailureAPICode      string                         `json:"photo_failure_api_code,omitempty"`
	PhotoFailureOperation    string                         `json:"photo_failure_operation,omitempty"`
	PhotoFailureDetail       string                         `json:"photo_failure_detail,omitempty"`
	PhotoFailureRetryAt      *time.Time                     `json:"photo_failure_retry_at,omitempty"`
	PhotoAttemptOrigin       string                         `json:"photo_attempt_origin,omitempty"`
	PhotoAttemptCount        int                            `json:"photo_attempt_count,omitempty"`
	PhotoStatus              string                         `json:"photo_status,omitempty"`
	ResearchAlgorithmVersion int                            `json:"research_algorithm_version,omitempty"`
	ResearchRefreshAvailable *bool                          `json:"research_refresh_available,omitempty"`
	ResearchBlockReason      string                         `json:"research_block_reason,omitempty"`
	House                    any                            `json:"house,omitempty"`
	Name                     string                         `json:"name,omitempty"`
	Address                  string                         `json:"address,omitempty"`
	Lat                      float64                        `json:"lat"`
	Lon                      float64                        `json:"lon"`
	Sources                  []Source                       `json:"sources"`
	Info                     map[string]Fact                `json:"info,omitempty"`
	Reason                   string                         `json:"reason,omitempty"`
	BuildingStatus           string                         `json:"building_status,omitempty"`
	BuildingStage            string                         `json:"building_stage,omitempty"`
	BuildingReason           string                         `json:"building_reason,omitempty"`
	ResearchScope            string                         `json:"research_scope,omitempty"`
	SiteSourceID             string                         `json:"site_source_id,omitempty"`
	SiteStatus               string                         `json:"site_status,omitempty"`
	SiteStage                string                         `json:"site_stage,omitempty"`
	SiteReason               string                         `json:"site_reason,omitempty"`
	SiteScope                string                         `json:"site_scope,omitempty"`
	SiteInfo                 map[string]Fact                `json:"site_info,omitempty"`
	ManagedSiteAvailable     bool                           `json:"managed_site_available,omitempty"`
	ResearchAccuracy         string                         `json:"research_accuracy,omitempty"`
	ResearchAlgorithm        string                         `json:"research_algorithm,omitempty"`
	ManagedRefreshAvailable  bool                           `json:"managed_refresh_available,omitempty"`
	Quota                    *ResearchQuota                 `json:"quota,omitempty"`

	YandexPhotoSearchAvailable *bool `json:"yandex_photo_search_available,omitempty"`
}
type Researcher func(context.Context, string, string, string) (map[string]Fact, error)

// ResearchRequest derives only from the selected map feature, not client input.
// Optional enriched map identity, populated only from accepted OSM evidence.
type RetrievalIdentity struct {
	Name, Address, Locality, Scope string
	Aliases                        []string
}
type ResearchRequest struct {
	UnifiedContainsPoint    func(lon, lat float64) bool `json:"-"`
	UnifiedSourceURLs       []string                    `json:"-"`
	UnifiedFields           []string                    `json:"-"`
	NightExperiment         bool                        `json:"-"`
	AcceptedClaims          *map[string][]Fact          `json:"-"`
	City, ID, Name, Address string
	Lat, Lon                float64
	PurposeOnly             bool
	ExplicitPhoto           bool
	PhotoOnly               bool
	Refresh                 bool
	SkipPhoto               bool
	Trace                   *TraceRecorder
	RetrievalIdentity       *RetrievalIdentity
	Managed                 bool
	Scope                   string
	AnchorID                string
	Accuracy                string
	PhotoSourceURL          string                       `json:",omitempty"`
	PhotoSnapshot           string                       `json:",omitempty"`
	PhotoFootprintsSHA256   string                       `json:",omitempty"`
	PhotoCandidateTitle     string                       `json:"-"` // discovery only, never a cached identity change
	PhotoReferenceSink      func(*houses.PhotoReference) `json:"-"` // internal explicit free metadata-only candidate

	AllowYandexPhotoDiscovery bool            `json:"-"` // owner explicit reserved attempt only
	YandexPhotoReserved       bool            `json:"-"`
	YandexPhotoSkipFree       bool            `json:"-"` // exact completed free no-match, distinct Yandex attempt only
	CommonsGate               *CommonsCircuit `json:"-"`
	PhotoOrigin               string          `json:"-"`
}
type LicensedPhoto struct {
	Source         string   `json:"source"`
	Page           string   `json:"page"`
	Author         string   `json:"author"`
	License        string   `json:"license"`
	LicenseURL     string   `json:"license_url,omitempty"`
	CheckedAt      string   `json:"checked_at"`
	Lat            float64  `json:"lat"`
	Lon            float64  `json:"lon"`
	CoordinateKind string   `json:"coordinate_kind,omitempty"`
	IdentityBasis  string   `json:"identity_basis,omitempty"`
	SubjectID      string   `json:"subject_id,omitempty"`
	SourceSHA1     string   `json:"source_sha1,omitempty"`
	SourceSHA256   string   `json:"source_sha256,omitempty"`
	CaptureDate    string   `json:"capture_date,omitempty"`
	CameraLat      *float64 `json:"camera_lat,omitempty"`
	CameraLon      *float64 `json:"camera_lon,omitempty"`
	Usage          string   `json:"usage,omitempty"`
}
type ResearchResult struct {
	UnifiedFreeUnsupported bool
	UnifiedDiagnostics     *UnifiedDiagnostics
	Claims                 map[string][]Fact
	Facts                  map[string]Fact
	Photo                  *LicensedPhoto
	PhotoAttempted         bool
	PhotoFailure           PhotoFailure
	PhotoReference         *houses.PhotoReference
}
type FullResearcher func(context.Context, ResearchRequest, func(string)) (ResearchResult, error)

type record struct {
	AutoPhotoAttempt      bool                   `json:"auto_photo_attempt,omitempty"`
	Status                string                 `json:"status"`
	Stage                 string                 `json:"stage,omitempty"`
	PhotoIdentity         string                 `json:"photo_identity,omitempty"`
	Photo                 *LicensedPhoto         `json:"photo,omitempty"`
	PhotoCheckedAt        time.Time              `json:"photo_checked_at,omitzero"`
	PhotoFailureCode      string                 `json:"photo_failure_code,omitempty"`
	PhotoFailureStatus    int                    `json:"photo_failure_status,omitempty"`
	PhotoFailureAt        time.Time              `json:"photo_failure_at,omitzero"`
	PhotoFailureAPICode   string                 `json:"photo_failure_api_code,omitempty"`
	PhotoFailureOperation string                 `json:"photo_failure_operation,omitempty"`
	PhotoFailureDetail    string                 `json:"photo_failure_detail,omitempty"`
	PhotoFailureRetryAt   time.Time              `json:"photo_failure_retry_at,omitzero"`
	PhotoAttemptOrigin    string                 `json:"photo_attempt_origin,omitempty"`
	PhotoAttemptCount     int                    `json:"photo_attempt_count,omitempty"`
	FreePhotoCompleted    bool                   `json:"free_photo_completed,omitempty"`
	PhotoOnly             bool                   `json:"photo_only,omitempty"`
	Refresh               bool                   `json:"refresh,omitempty"`
	AlgorithmVersion      int                    `json:"research_algorithm_version,omitempty"`
	FactClaims            map[string][]Fact      `json:"fact_claims,omitempty"`
	Info                  map[string]Fact        `json:"info,omitempty"`
	At                    time.Time              `json:"at"`
	Reason                string                 `json:"reason,omitempty"`
	AnchorVersion         int                    `json:"anchor_version,omitempty"`
	AnchorID              string                 `json:"anchor_id,omitempty"`
	ManagedAttempted      bool                   `json:"managed_attempted,omitempty"`
	ResearchAccuracy      string                 `json:"research_accuracy,omitempty"`
	ResearchAlgorithm     string                 `json:"research_algorithm,omitempty"`
	TraceRunID            string                 `json:"trace_run_id,omitempty"`
	TraceCommitted        bool                   `json:"trace_committed,omitempty"`
	TraceFinishedAt       time.Time              `json:"trace_finished_at,omitzero"`
	TraceErrorStage       string                 `json:"trace_error_stage,omitempty"`
	PhotoReference        *houses.PhotoReference `json:"photo_reference,omitempty"`

	YandexPhotoAttempted bool `json:"yandex_photo_attempted,omitempty"`
}
type journal struct {
	NightBatch              *NightBatch             `json:"night_batch,omitempty"`
	NightAttempts           map[string]NightAttempt `json:"night_attempts,omitempty"`
	NightStoppedReason      string                  `json:"night_stopped_reason,omitempty"`
	MoscowPhotoReservations map[string]bool         `json:"moscow_photo_reservations,omitempty"`
	MoscowReservations      map[string]bool         `json:"moscow_research_reservations,omitempty"`
	AutoPhotoDay            string                  `json:"auto_photo_day,omitempty"`
	AutoPhotoTotal          int                     `json:"auto_photo_total,omitempty"`
	AutoPhotoUsers          map[string]int          `json:"auto_photo_users,omitempty"`
	AutoPhotoLastAt         time.Time               `json:"auto_photo_last_at,omitzero"`
	Version                 int                     `json:"version"`
	Day                     string                  `json:"day"`
	Total                   int                     `json:"total"`
	OwnerTotal              int                     `json:"owner_total,omitempty"`
	Users                   map[string]int          `json:"users"`
	Records                 map[string]record       `json:"records"`
	PilotReservations       map[string]bool         `json:"managed_pilot_reservations,omitempty"`
}
type Research struct {
	moscowEnabled  bool
	moscowLimit    int
	revision       uint64
	mu             sync.Mutex
	filename       string
	db             journal
	researcher     FullResearcher
	limit, perUser int
	slots          chan struct{}
	now            func() time.Time
	photoBackfill  bool
	purposeEnabled bool
	managedEnabled bool
	pilotLimit     int
	policyVersion  int
	traces         *traceStore
	photoIDs       map[string]string
	commons        *CommonsCircuit
}

const researchAlgorithmVersion = 3

func key(city, id string) string     { return CityID(city) + "/" + id }
func siteKey(city, id string) string { return "site/" + key(city, id) }
func (m *Map) EnableResearch(dir string, limit, perUser int, fn Researcher) error {
	if fn == nil {
		return nil
	}
	err := m.EnableFullResearch(dir, limit, perUser, func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		stage("research")
		facts, err := fn(ctx, req.City, req.Name, req.Address)
		return ResearchResult{Facts: facts}, err
	})
	if m.research != nil {
		m.research.photoBackfill = false
		m.research.policyVersion = 0
	}
	return err
}
func (m *Map) EnableFullResearch(dir string, limit, perUser int, fn FullResearcher) error {
	if dir == "" || fn == nil || limit <= 0 || perUser <= 0 {
		return nil
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	r := &Research{filename: filepath.Join(dir, "research.json"), researcher: fn, photoBackfill: true, policyVersion: researchAlgorithmVersion, limit: limit, perUser: perUser, slots: make(chan struct{}, 2), now: time.Now, db: journal{Version: 1, Users: map[string]int{}, Records: map[string]record{}}}
	data, err := os.ReadFile(r.filename)
	if err == nil {
		if err = json.Unmarshal(data, &r.db); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	if r.db.Version != 1 || r.db.Users == nil || r.db.Records == nil {
		return errors.New("invalid research journal")
	}
	if r.db.MoscowPhotoReservations == nil {
		r.db.MoscowPhotoReservations = map[string]bool{}
	}
	if r.db.MoscowReservations == nil {
		r.db.MoscowReservations = map[string]bool{}
	}
	if r.db.PilotReservations == nil {
		r.db.PilotReservations = map[string]bool{}
	}
	r.recoverNightLocked()
	// A model call could have been charged before the crash. Do not replay it
	// automatically; keep its reserved quota and require a later deliberate retry.
	for id, rec := range r.db.Records {
		if rec.Status == "researching" {
			rec.TraceCommitted = false
			if rec.PhotoOnly {
				rec.Status = "partial"
				if strings.HasPrefix(id, "photo/") {
					rec.Status = "failed"
					rec.At = r.now().UTC()
				}
				rec.Stage = "failed"
				rec.Reason = "photo_search_interrupted"
				rec.PhotoCheckedAt = r.now().UTC()
				rec.PhotoOnly = false
				r.db.Records[id] = rec
				continue
			}
			if rec.Refresh && (len(rec.Info) > 0 || rec.Photo != nil) {
				rec.Status = "partial"
				rec.Stage = "failed"
				rec.Reason = "research_refresh_interrupted"
				rec.Refresh = false
				r.db.Records[id] = rec
				continue
			}
			rec.Refresh = false
			rec.Status = "failed"
			rec.Stage = "failed"
			rec.Reason = "interrupted"
			if strings.HasPrefix(id, "purpose/") {
				rec.Reason = "purpose_search_interrupted"
			}
			rec.At = r.now().UTC()
			r.db.Records[id] = rec
		}
	}
	if err := r.save(); err != nil {
		return err
	}
	traces, traceErr := openTraceStore(dir, r.now, r.db.Records)
	if traceErr != nil {
		fmt.Fprintln(os.Stderr, "research trace storage unavailable")
	} else {
		r.traces = traces
	}
	r.photoIDs = map[string]string{}
	for k, rec := range r.db.Records {
		if rec.Photo == nil {
			continue
		}
		k, ok := strings.CutPrefix(k, "photo/")
		if !ok {
			continue
		}
		city, id, ok := strings.Cut(k, "/")
		if !ok || !licensedCity(city) {
			continue
		}
		hid := houses.House{CityID: city, FeatureID: id}.ID()
		if old, exists := r.photoIDs[hid]; exists && old != k {
			r.photoIDs[hid] = ""
		} else {
			r.photoIDs[hid] = k
		}
	}
	r.commons = OpenCommonsCircuit(dir, func() time.Time { return r.now() })
	r.commons.seedRecent(r.db.Records)
	m.research = r
	return nil
}
func (r *Research) save() error {
	data, err := json.Marshal(r.db)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(filepath.Dir(r.filename), ".research-")
	if err != nil {
		return err
	}
	defer os.Remove(file.Name())
	if _, err = file.Write(data); err != nil {
		file.Close()
		return err
	}
	if err = file.Sync(); err != nil {
		file.Close()
		return err
	}
	if err = file.Close(); err != nil {
		return err
	}
	if err = os.Rename(file.Name(), r.filename); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(r.filename))
	if err != nil {
		return err
	}
	defer dir.Close()
	if err := dir.Sync(); err != nil {
		return err
	}
	r.revision++
	return nil
}
func (r *Research) hasFacts(city, id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.db.Records[key(city, id)]
	return len(rec.Info) > 0 || rec.Photo != nil && validLicensedPhoto(rec.Photo)
}
func (r *Research) read(city, id string) record {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.db.Records[key(city, id)]
}
func (r *Research) readKey(k string) record { r.mu.Lock(); defer r.mu.Unlock(); return r.db.Records[k] }
func genericManagedName(name string) bool {
	s := searchKey(name)
	if s == "" || anonymousOSMName(s) {
		return true
	}
	switch s {
	case "hotel", "resort", "cafe", "coffee", "restaurant", "bar", "market", "shop", "school", "temple", "clinic", "pharmacy", "hospital", "supermarket", "building", "guesthouse", "hostel", "villa", "apartments":
		return true
	}
	// Short real Thai names may be meaningful; single-character or bare
	// Latin labels are never distinctive identity without a full address.
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Thai, r) }) {
		return utf8.RuneCountInString(s) < 2
	}
	return utf8.RuneCountInString(s) < 3
}
func distinctiveManagedAddress(a, local string) bool {
	return strings.ContainsAny(a, "0123456789") && len(strings.Fields(a)) >= 3 && (strings.TrimSpace(local) != "" || strings.Contains(strings.ToLower(a), "samui") || strings.Contains(a, "สมุย"))
}
func (m *Map) managedAnchor(city, id string) (*OSMIdentity, bool) {
	if city != "samui" {
		return nil, false
	}
	x, ok := m.OSMIdentity(city, id)
	if !ok || x.Name == "" && x.Address == "" {
		return nil, false
	}
	if genericManagedName(x.Name) && !distinctiveManagedAddress(x.Address, x.Locality) {
		return nil, false
	}
	// A same-name site at another footprint is not safely disambiguated by
	// containment alone. Require distinct known addresses for duplicates.
	for other, y := range m.osm.results {
		if other == id || y.Decision != "accepted" || searchKey(x.Name) == "" || searchKey(x.Name) != searchKey(y.Name) {
			continue
		}
		if x.Address == "" || y.Address == "" || searchKey(x.Address) == searchKey(y.Address) {
			return nil, false
		}
	}
	return x, true
}
func (m *Map) validBuildingAnchor(city, id, sourceID string, version int) bool {
	x, ok := m.managedAnchor(city, id)
	return ok && x.Scope == "building" && x.SourceID == sourceID && x.SourceVersion == version
}
func (m *Map) Detail(city, id string) (Detail, bool) {
	if d := m.metro[city]; d != nil {
		f, ok := d.byID(id)
		if !ok {
			return Detail{}, false
		}
		return m.canonicalDetail(m.attachPurpose(m.attachPhoto(m.attachMoscowResearch(metroDetail(city, f, d.manifest.Snapshot))))), true
	}
	if MetroCity(city) {
		return Detail{}, false
	}
	d, ok := m.detailWithSite(city, id, false)
	return m.canonicalDetail(m.attachPurpose(m.attachPhoto(d))), ok
}
func (m *Map) EnrichedDetail(city, id string) (Detail, bool) {
	if MetroCity(city) {
		return m.Detail(city, id)
	}
	d, ok := m.detailWithSite(city, id, true)
	return m.canonicalDetail(m.attachPurpose(m.attachPhoto(d))), ok
}
func (m *Map) detailWithSite(city, id string, overlay bool) (Detail, bool) {
	d, ok := m.detailBuilding(city, id)
	if !ok {
		return d, false
	}
	// Read-only capability independent of the caller's enrichment toggle.
	// Preserve the existing job status, reason, fields and saved facts: this
	// reports only whether a fresh paid research request may be started.
	if m.reviewedSiteLabelUnresolved(city, id) {
		d.ResearchBlockReason = "site_identity_label_unresolved"
		no := false
		d.ResearchRefreshAvailable = &no
		d.ManagedRefreshAvailable = false
		d.ManagedSiteAvailable = false
	}
	anchor, accepted := m.managedAnchor(city, id)
	if !accepted {
		return d, true
	}
	if anchor.Scope == "building" {
		if m.research != nil && m.research.pilotAvailable(city, id) && d.Status == "metadata_only" {
			d.ManagedRefreshAvailable = true
		}
		return d, true
	}
	if anchor.Scope != "site" {
		return d, true
	}
	d.BuildingStatus, d.BuildingStage, d.BuildingReason = d.Status, d.Stage, d.Reason
	d.ManagedRefreshAvailable = false
	d.SiteSourceID = anchor.SourceID
	d.SiteStatus = "metadata_only"
	if m.research == nil {
		return d, true
	}
	r := m.research
	site := r.readKey(siteKey(city, id))
	building := r.read(city, id)
	if site.AnchorID != anchor.SourceID || site.AnchorVersion != anchor.SourceVersion {
		site = record{}
	}
	d.ManagedSiteAvailable = d.ResearchBlockReason == "" && r.pilotAvailable(city, id) && (site.Status == "" || site.Status == "failed" && r.now().Sub(site.At) >= 10*time.Minute || site.Status == "not_found" && r.now().Sub(site.At) >= 30*24*time.Hour)
	if site.Status == "" {
		return d, true
	}
	d.SiteStatus, d.SiteStage, d.SiteReason = site.Status, site.Stage, site.Reason
	d.SiteInfo = normalizeSiteFacts(site.Info)
	// Top-level progress mirrors the currently active/latest site job, without
	// ever adding its facts or photo to the building payload.
	siteTime := site.TraceFinishedAt
	if siteTime.IsZero() {
		siteTime = site.At
	}
	buildingTime := building.TraceFinishedAt
	if buildingTime.IsZero() {
		buildingTime = building.At
	}
	if overlay && (site.Status == "researching" || building.Status != "researching" && !siteTime.Before(buildingTime)) {
		d.Status, d.Stage, d.Reason = site.Status, site.Stage, site.Reason
		d.ResearchScope, d.ResearchAlgorithm, d.ResearchAccuracy = "site", "managed", site.ResearchAccuracy
	}
	return d, true
}
func normalizeSiteFacts(facts map[string]Fact) map[string]Fact {
	out := map[string]Fact{}
	for _, field := range []string{"name", "purpose"} {
		if f, ok := facts[field]; ok && f.Value != "" && f.Source.URL != "" {
			out[field] = f.WithProvenance(f.IsVerified())
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
func (m *Map) detailBuilding(city, id string) (Detail, bool) {
	f, ok := m.Feature(city, id)
	if !ok {
		return Detail{}, false
	}
	d := Detail{ID: id, City: CityID(city), Status: "metadata_only", Name: f.Properties.Name, Address: f.Properties.Address, Lat: f.center[1], Lon: f.center[0], Sources: []Source{}}
	if f.Properties.SourceURL != "" {
		d.Sources = append(d.Sources, Source{URL: f.Properties.SourceURL, Title: f.Properties.Source})
	}
	if f.house != nil {
		d.Status = "known"
		d.House = *f.house
		d.Sources = append(d.Sources, Source{URL: "https://kontikimaps.ru/how-old/cities250/datasets/", Title: "How old is this house (ODbL)"})
		return d, true
	}
	if d.City == "samui" {
		d.House = samuiHouse(d, nil)
		d.PhotoStatus = "not_tried"
	}
	anchored := false
	if m.research != nil {
		rec := m.research.read(city, id)
		if rec.AnchorID != "" {
			if x, ok := m.managedAnchor(city, id); ok && x.Scope == "building" && x.SourceID == rec.AnchorID && x.SourceVersion == rec.AnchorVersion {
				anchored = true
			}
		}
	}
	if strings.TrimSpace(d.Name) == "" && strings.TrimSpace(d.Address) == "" && !anchored {
		d.Reason = "unidentified_building"
		return d, true
	}
	if d.City == "samui" && !m.uniqueFeature(f) && !anchored {
		d.Reason = "ambiguous_building"
		return d, true
	}
	if m.research != nil {
		rec := m.research.read(city, id)
		d.Info = normalizedFacts(rec.Info)
		if d.City == "samui" {
			attachPhotoFailure(&d, rec)
		}
		d.Stage = rec.Stage
		d.Reason = rec.Reason
		if d.City == "samui" {
			d.ResearchAlgorithmVersion = rec.AlgorithmVersion
			d.ResearchScope = "building"
			d.ResearchAlgorithm = rec.ResearchAlgorithm
			d.ResearchAccuracy = rec.ResearchAccuracy
			if d.ResearchAlgorithm == "" && rec.Status != "" {
				d.ResearchAlgorithm = "classic"
			}
			d.ManagedRefreshAvailable = m.research.pilotAvailable(city, id) && !rec.ManagedAttempted && (rec.Status == "not_found" || rec.Status == "partial")
			refresh := refreshAvailable(d.City, rec, m.research.policyVersion)
			d.ResearchRefreshAvailable = &refresh
			switch {
			case rec.Photo != nil && validLicensedPhoto(rec.Photo) && photoNear(d.Lat, d.Lon, rec.Photo):
				d.PhotoStatus = "ready"
			case rec.Status == "researching" && (rec.PhotoOnly || rec.Stage == "photos"):
				d.PhotoStatus = "searching"
			case !rec.PhotoCheckedAt.IsZero():
				d.PhotoStatus = "not_found"
			default:
				d.PhotoStatus = "not_tried"
			}
		}
		if rec.Status != "" {
			d.Status = rec.Status
		}
		fields := make([]string, 0, len(rec.Info))
		for field := range rec.Info {
			fields = append(fields, field)
		}
		sort.Strings(fields)
		for _, field := range fields {
			fact := rec.Info[field]
			seen := false
			for _, s := range d.Sources {
				seen = seen || s.URL == fact.Source.URL
			}
			if !seen {
				d.Sources = append(d.Sources, fact.Source)
			}
		}
		if d.City == "samui" {
			if rec.Photo != nil && validLicensedPhoto(rec.Photo) && photoNear(d.Lat, d.Lon, rec.Photo) {
				d.Sources = append(d.Sources, Source{URL: rec.Photo.Page, Title: "Wikimedia Commons · " + rec.Photo.License})
			}
			d.House = samuiHouse(d, rec.Photo)
		}

	}
	return d, true
}
func (m *Map) uniqueFeature(f *Feature) bool {
	if m.samuiSearch == nil {
		return false
	}
	name, address := samuiSearchName(f.Properties.Name), strings.TrimSpace(f.Properties.Address)
	label := name
	if name != "" && address != "" && searchKey(name) != searchKey(address) {
		label = name + " — " + address
	} else if label == "" {
		label = address
	}
	return label != "" && m.samuiSearch.aliases[searchKey(label)] == f
}
func normalizedFacts(facts map[string]Fact) map[string]Fact {
	if len(facts) == 0 {
		return nil
	}
	result := make(map[string]Fact, len(facts))
	for field, f := range facts {
		result[field] = f.WithProvenance(f.IsVerified())
	}
	return result
}
func refreshAvailable(city string, rec record, version int) bool {
	if city != "samui" || version == 0 || rec.AlgorithmVersion >= version {
		return false
	}
	if rec.Status == "not_found" {
		return true
	}
	if rec.Status != "partial" && rec.Status != "known" {
		return false
	}
	for _, field := range []string{"purpose", "years", "architect", "style"} {
		if rec.Info[field].Value == "" {
			return true
		}
	}
	return false
}

// Existing verified facts are never replaced by the weaker tier or a
// contradictory proposed value. New sourced fields may supplement the card;
// a newly verified fact can upgrade a prior AI-only field.
func mergeResearchFacts(old, found map[string]Fact) map[string]Fact {
	result := normalizedFacts(old)
	if result == nil {
		result = map[string]Fact{}
	}
	for field, f := range found {
		prior, exists := result[field]
		if !exists || !prior.IsVerified() && f.IsVerified() {
			result[field] = f.WithProvenance(f.IsVerified())
		}
	}
	if len(result) == 0 {
		return nil
	}
	return result
}

// ResearchQuota is a read-only snapshot of the paid text-research allowance.
// Owner allowances are not charged to the visitor pool.
type ResearchQuota struct {
	MoscowManagedRetrievalAvailable bool      `json:"moscow_managed_retrieval_available,omitempty"`
	MoscowPilotReservedMilliRub     *int      `json:"moscow_pilot_reserved_milli_rub,omitempty"`
	MoscowPilotRemaining            *int      `json:"moscow_pilot_remaining,omitempty"`
	Enabled                         bool      `json:"enabled"`
	PilotRemaining                  *int      `json:"pilot_remaining,omitempty"`
	ManagedRetrievalAvailable       bool      `json:"managed_retrieval_available"`
	Unlimited                       bool      `json:"unlimited"`
	PersonalRemaining               *int      `json:"personal_remaining,omitempty"`
	GlobalRemaining                 *int      `json:"global_remaining,omitempty"`
	ResetAt                         time.Time `json:"reset_at"`
	Busy                            bool      `json:"busy"`
}

func nextUTCReset(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, time.UTC)
}
func (m *Map) Quota(user string, owner bool) ResearchQuota {
	r := m.research
	if r == nil {
		return ResearchQuota{Unlimited: owner, ResetAt: nextUTCReset(time.Now())}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now().UTC()
	q := ResearchQuota{Enabled: true, Unlimited: owner, ManagedRetrievalAvailable: owner && r.managedEnabled, ResetAt: nextUTCReset(now), Busy: len(r.slots) == cap(r.slots)}
	if owner {
		reserved := r.moscowReservedMilliRub()
		q.MoscowPilotReservedMilliRub = &reserved
	}
	if owner && r.moscowEnabled {
		q.MoscowManagedRetrievalAvailable = true
		remaining := max(0, r.moscowLimit-len(r.db.MoscowReservations))
		q.MoscowPilotRemaining = &remaining
	}
	if q.ManagedRetrievalAvailable {
		remaining := max(0, r.pilotLimit-len(r.db.PilotReservations))
		q.PilotRemaining = &remaining
	}
	if !owner {
		personal, total := r.perUser, r.limit
		if r.db.Day == now.Format(time.DateOnly) {
			personal = max(0, personal-r.db.Users[user])
			total = max(0, total-r.db.Total)
		}
		q.PersonalRemaining, q.GlobalRemaining = &personal, &total
	}
	return q
}
func (m *Map) Start(ctx context.Context, city, id, user string) (Detail, int, error) {
	return m.StartAuthenticated(ctx, city, id, user, false)
}

// StartAuthenticated receives owner only from the verified server auth service,
// never from a client-supplied username, role, or request body.
func (m *Map) EnableManagedRetrieval(enabled bool) { m.ConfigureManagedRetrievalPilot(enabled, 10) }
func (m *Map) ConfigureManagedRetrievalPilot(enabled bool, limit int) {
	if m.research != nil {
		m.research.managedEnabled = enabled && limit > 0 && limit <= 10
		if m.research.managedEnabled {
			m.research.pilotLimit = limit
		}
	}
}
func (r *Research) pilotAvailable(city, id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.managedEnabled && !r.db.PilotReservations[key(city, id)] && len(r.db.PilotReservations) < r.pilotLimit
}
func (m *Map) StartAuthenticated(ctx context.Context, city, id, user string, owner bool) (Detail, int, error) {
	return m.StartAlgorithm(ctx, city, id, user, owner, "classic")
}
func (m *Map) StartAlgorithm(ctx context.Context, city, id, user string, owner bool, algorithm string) (Detail, int, error) {
	return m.StartAlgorithmAccuracy(ctx, city, id, user, owner, algorithm, "")
}
func (m *Map) StartAlgorithmAccuracy(_ context.Context, city, id, user string, owner bool, algorithm, accuracy string) (Detail, int, error) {
	if city == "msk" {
		return m.startMoscowResearch(city, id, user, owner, algorithm, accuracy)
	}
	if MetroCity(city) {
		d, ok := m.Detail(city, id)
		if !ok {
			return d, 404, nil
		}
		d.Reason = "city_research_not_enabled"
		return d, 503, nil
	}
	d, ok := m.detailBuilding(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	if algorithm == "" {
		algorithm = "classic"
	}
	if algorithm != "managed" && algorithm != "classic" {
		d.Reason = "unsupported_research_algorithm"
		return d, 400, nil
	}
	managed := algorithm == "managed"
	responseDetail := m.Detail
	if managed {
		responseDetail = m.EnrichedDetail
	}
	if accuracy == "" && managed {
		accuracy = "balanced"
	}
	if managed && accuracy != "strict" && accuracy != "balanced" && accuracy != "expanded" || !managed && accuracy != "" {
		d.Reason = "unsupported_research_accuracy"
		return d, 400, nil
	}
	if managed && (!owner || d.City != "samui") {
		d.Reason = "managed_retrieval_owner_only"
		return d, 403, nil
	}
	if managed && (m.research == nil || !m.research.managedEnabled) {
		d.Reason = "managed_retrieval_disabled"
		return d, 503, nil
	}
	// Exact reviewed stale/generic site labels are display evidence only.
	// Do not start a new paid lookup for the whole building or establishment
	// under a discredited name. Leave already accepted jobs and saved facts
	// intact; reads still expose their existing state, with no new work.
	if m.reviewedSiteLabelUnresolved(city, id) {
		d, _ = responseDetail(city, id)
		if d.Status == "researching" {
			return d, 202, nil
		}
		d.Reason = "site_identity_label_unresolved"
		return d, 200, nil
	}
	var anchor *OSMIdentity
	if managed {
		anchor, _ = m.managedAnchor(city, id)
	}
	site := anchor != nil && anchor.Scope == "site"
	reqName, reqAddress := d.Name, d.Address
	if d.City == "samui" && anonymousOSMName(reqName) {
		reqName = ""
		if anchor == nil && !distinctiveManagedAddress(reqAddress, "") {
			d.Reason = "unidentified_building"
			return d, 200, nil
		}
	}
	if anchor != nil {
		if site || reqName == "" {
			reqName = anchor.Name
		}
		if site || reqAddress == "" {
			reqAddress = anchor.Address
		}
		if genericManagedName(reqName) && distinctiveManagedAddress(reqAddress, anchor.Locality) {
			reqName = ""
		}
	}
	if managed && anchor == nil && genericManagedName(reqName) && !distinctiveManagedAddress(reqAddress, "") {
		d.Reason = "unidentified_building"
		return d, 200, nil
	}
	if d.Reason == "ambiguous_building" && anchor == nil || (d.City != "samui" && (d.Status == "known" || d.Status == "partial")) {
		return d, 200, nil
	}
	if strings.TrimSpace(reqName) == "" && strings.TrimSpace(reqAddress) == "" {
		d.Reason = "unidentified_building"
		return d, 200, nil
	}
	r := m.research
	if r == nil {
		if d.Status == "known" || d.Status == "partial" {
			return d, 200, nil
		}
		d.Reason = "research_disabled"
		return d, 503, nil
	}
	idKey := key(city, id)
	otherKey := siteKey(city, id)
	if site {
		idKey, otherKey = otherKey, idKey
	}
	r.mu.Lock()
	if r.db.Records[otherKey].Status == "researching" || (r.db.Records[photoKey(city, id)].Status == "researching" || r.db.Records[purposeKey(city, id)].Status == "researching") {
		r.mu.Unlock()
		d, _ = responseDetail(city, id)
		d.Reason = "busy"
		return d, 429, nil
	}
	priorRec := r.db.Records[idKey]
	rec := priorRec
	if site && (rec.AnchorID != anchor.SourceID || rec.AnchorVersion != anchor.SourceVersion) {
		rec = record{}
	}
	now := r.now().UTC()
	photoOnly := false
	refresh := refreshAvailable(d.City, rec, r.policyVersion) || managed && !rec.ManagedAttempted && (rec.Status == "not_found" || rec.Status == "partial" || rec.Status == "known")
	switch rec.Status {
	case "researching":
		r.mu.Unlock()
		d, _ = responseDetail(city, id)
		return d, 202, nil
	case "partial", "known":
		// Ordinary card research is text-only for every role. Photo addition requires an explicit admin workflow.
		if !photoOnly && !refresh {
			r.mu.Unlock()
			d, _ = responseDetail(city, id)
			return d, 200, nil
		}
	case "not_found":
		if !refresh && now.Sub(rec.At) < 30*24*time.Hour {
			r.mu.Unlock()
			d, _ = responseDetail(city, id)
			return d, 200, nil
		}
	case "failed":
		if now.Sub(rec.At) < 10*time.Minute {
			r.mu.Unlock()
			d, _ = responseDetail(city, id)
			return d, 200, nil
		}
	}
	if !photoOnly && OrdinaryPaidPaused(now) {
		r.mu.Unlock()
		d, _ = responseDetail(city, id)
		d.Reason = "night_experiment_active"
		return d, 429, nil
	}
	pilotKey := key(city, id)
	if managed && !photoOnly {
		if r.db.PilotReservations[pilotKey] {
			r.mu.Unlock()
			d.Reason = "managed_pilot_already_used"
			return d, 429, nil
		}
		if len(r.db.PilotReservations) >= r.pilotLimit {
			r.mu.Unlock()
			d.Reason = "managed_pilot_limit"
			return d, 429, nil
		}
	}
	if r.db.Day != now.Format(time.DateOnly) {
		r.db.Day = now.Format(time.DateOnly)
		r.db.Total = 0
		r.db.OwnerTotal = 0
		r.db.Users = map[string]int{}
	}
	if !photoOnly && !owner && (r.db.Total >= r.limit || r.db.Users[user] >= r.perUser) {
		r.mu.Unlock()
		d.Reason = "daily_limit"
		return d, 429, nil
	}
	// No unbounded queue: return busy without consuming quota.
	select {
	case r.slots <- struct{}{}:
	default:
		r.mu.Unlock()
		d.Reason = "busy"
		return d, 429, nil
	}
	if len(r.db.Records) >= 50000 && rec.Status == "" {
		<-r.slots
		r.mu.Unlock()
		d.Reason = "catalog_limit"
		return d, 503, nil
	}
	if photoOnly {
		refresh = false
		// Keep verified facts visible; no paid text-model request is made.
		pending := rec
		pending.Status, pending.Stage, pending.PhotoOnly = "researching", "photos", true
		r.db.Records[idKey] = pending
	} else {
		pending := rec
		pending.Status, pending.Stage, pending.Reason = "researching", "identification", ""
		pending.Refresh = refresh
		pending.PhotoOnly = false
		pending.ResearchAlgorithm = algorithm
		pending.ResearchAccuracy = accuracy
		if anchor != nil {
			pending.AnchorID = anchor.SourceID
			pending.AnchorVersion = anchor.SourceVersion
		}
		if managed {
			pending.ManagedAttempted = true
			r.db.PilotReservations[pilotKey] = true
		}
		// Reserve the policy upgrade before any paid work. A crash cannot
		// consume the same one-time refresh again automatically.
		if d.City == "samui" {
			pending.AlgorithmVersion = r.policyVersion
		}
		if !refresh {
			pending.At = now
		}
		r.db.Records[idKey] = pending
		if owner {
			r.db.OwnerTotal++
		} else {
			r.db.Total++
			r.db.Users[user]++
		}
	}

	req := ResearchRequest{City: d.City, ID: d.ID, Name: reqName, Address: reqAddress, Lat: d.Lat, Lon: d.Lon, PhotoOnly: photoOnly, Refresh: refresh, Managed: managed && !photoOnly, Accuracy: accuracy, SkipPhoto: true}
	req.Scope = "building"
	if anchor != nil {
		req.AnchorID = anchor.SourceID
		req.RetrievalIdentity = &RetrievalIdentity{Name: anchor.Name, Address: anchor.Address, Locality: anchor.Locality, Scope: anchor.Scope, Aliases: append([]string(nil), anchor.Aliases...)}
		if genericManagedName(anchor.Name) {
			req.RetrievalIdentity.Name = ""
			req.RetrievalIdentity.Aliases = nil
		}
	}
	if site {
		req.Scope = "site"
		req.SkipPhoto = true
	}
	req.Trace = r.traces.begin(req, r.db.Records[idKey].AlgorithmVersion, rec.Info, photoStatusFor(rec))
	pending := r.db.Records[idKey]
	pending.TraceRunID = req.Trace.ID()
	pending.TraceCommitted = false
	pending.TraceFinishedAt = time.Time{}
	pending.TraceErrorStage = ""
	r.db.Records[idKey] = pending
	if err := r.save(); err != nil {
		if managed && !photoOnly {
			delete(r.db.PilotReservations, pilotKey)
		}
		if !photoOnly {
			if owner {
				r.db.OwnerTotal--
			} else {
				r.db.Total--
				r.db.Users[user]--
			}
		}
		if priorRec.Status == "" {
			delete(r.db.Records, idKey)
		} else {
			r.db.Records[idKey] = priorRec
		}
		req.Trace.Error("queued", "storage_failed")
		req.Trace.Finish("failed", rec.Info, photoStatusFor(rec))
		<-r.slots
		r.mu.Unlock()
		return d, 500, err
	}
	r.mu.Unlock()
	// Independent of request context: the worker owns its own bounded timeout.
	go r.run(idKey, req)
	d, _ = responseDetail(city, id)
	return d, 202, nil
}

// setStage records actual work transitions; no external message is accepted as a stage.
func (r *Research) setStage(id, stage string) {
	switch stage {
	case "identification", "research", "searching_web", "reading_sources", "extracting", "checking_sources", "photos", "saving":
	default:
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	rec := r.db.Records[id]
	if rec.Status != "researching" || rec.Stage == stage {
		return
	}
	rec.Stage = stage
	r.db.Records[id] = rec
	if err := r.save(); err != nil {
		fmt.Fprintln(os.Stderr, "could not save research stage")
	}
}
func (r *Research) run(id string, req ResearchRequest) {
	defer func() { <-r.slots }()
	req.CommonsGate = r.commons
	req.PhotoOrigin = "research"
	if req.NightExperiment {
		req.PhotoOrigin = "night_research"
	} else if req.PhotoOnly {
		req.PhotoOrigin = "manual"
	}
	ctx, cancel := nightWorkerContext(req, 120*time.Second)
	defer cancel()
	if req.PhotoOnly {
		req.Trace.Skip("research")
		req.Trace.Skip("checking_sources")
		req.Trace.Stage("photos")
	} else {
		req.Trace.Stage("identification")
	}
	result, err := r.researcher(ctx, req, func(stage string) { r.setStage(id, stage); req.Trace.Stage(stage) })
	actualStage := r.readKey(id).Stage
	r.setStage(id, "saving")
	req.Trace.Stage("saving")
	now := r.now().UTC()
	// Defense in depth: a text-only request may never publish a
	// provider-supplied photo even if a provider ignores SkipPhoto.
	if req.SkipPhoto {
		result.Photo = nil
		result.PhotoAttempted = false
		result.PhotoFailure = PhotoFailure{}
	}
	if result.Photo != nil && (!validLicensedPhoto(result.Photo) || !photoNear(req.Lat, req.Lon, result.Photo)) {
		result.Photo = nil
	}
	old := r.readKey(id)
	if req.Scope == "site" {
		result.Facts = normalizeSiteFacts(result.Facts)
		result.Photo = nil
		result.PhotoAttempted = false
	}
	rec := record{PhotoIdentity: old.PhotoIdentity, AnchorID: old.AnchorID, AnchorVersion: old.AnchorVersion, Status: "partial", Stage: "done", Info: normalizedFacts(result.Facts), Photo: result.Photo, At: now, AlgorithmVersion: old.AlgorithmVersion, PhotoCheckedAt: old.PhotoCheckedAt, ManagedAttempted: old.ManagedAttempted, ResearchAlgorithm: old.ResearchAlgorithm, ResearchAccuracy: old.ResearchAccuracy}
	copyPhotoDiagnostics(&rec, old)
	if req.Scope != "site" {
		if result.PhotoAttempted || req.PhotoOnly {
			photoAttempt(&rec, req.PhotoOrigin)
		}
		failure := result.PhotoFailure
		if req.PhotoOnly && err != nil && failure.Code == "" {
			failure = PhotoFailureFor(err)
		}
		setPhotoFailure(&rec, failure, now)
	}
	// A later text refresh cannot invalidate or replace an already checked
	// licensed photo, nor repeat a completed no-match photo lookup.
	if old.Photo != nil && req.Scope != "site" {
		rec.Photo = old.Photo
	}
	if req.City == "samui" && (result.PhotoAttempted || result.Photo != nil || req.PhotoOnly) {
		rec.PhotoCheckedAt = now
	}
	if req.PhotoOnly {
		rec.Info, rec.At = old.Info, old.At
		if rec.Photo != nil {
			rec.At = now
		}
		if err != nil {
			rec.Stage = "failed"
			rec.Reason = "photo_search_failed"
		}
	} else if (req.Refresh && (len(old.Info) > 0 || old.Photo != nil)) || (req.SkipPhoto && old.Photo != nil) {
		rec.Info = mergeResearchFacts(old.Info, result.Facts)
		if len(rec.Info) == len(old.Info) && rec.Photo == old.Photo {
			rec.At = old.At
		}
		if err != nil {
			rec.Stage = "failed"
			rec.Reason = "research_refresh_failed"
		}
	} else if err != nil {
		rec.Status = "failed"
		rec.Stage = "failed"
		rec.Reason = "research_failed"
		if errors.Is(err, context.DeadlineExceeded) || ctx.Err() == context.DeadlineExceeded {
			rec.Reason = "research_timeout"
		}
		rec.Info = nil
		rec.Photo = nil
	} else if len(rec.Info) == 0 && rec.Photo == nil {
		rec.Status = "not_found"
		rec.Reason = "no_verified_facts"
	}

	if req.Scope == "building" {
		rec.FactClaims = houses.MergeBuildingClaims(old.FactClaims, old.Info)
		if err == nil && !req.PhotoOnly {
			for field, values := range result.Claims {
				if houses.BuildingField(field) {
					if rec.FactClaims == nil {
						rec.FactClaims = map[string][]Fact{}
					}
					rec.FactClaims[field] = append(rec.FactClaims[field], values...)
				}
			}
			rec.FactClaims = houses.MergeBuildingClaims(rec.FactClaims, result.Facts)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	// The card and its exact trace commit marker share one atomic file.
	rec.TraceRunID = req.Trace.ID()
	rec.TraceCommitted = rec.TraceRunID != ""
	rec.TraceFinishedAt = now
	if rec.Stage == "failed" {
		rec.TraceErrorStage = actualStage
	}
	r.db.Records[id] = rec
	if req.NightExperiment {
		status := rec.Status
		if rec.Stage == "failed" {
			status = "failed"
		}
		r.nightFinishLocked(req.City, req.ID, req.Accuracy, status, err != nil || rec.Stage == "failed" || result.PhotoFailure.Code != "")
	}
	if err := r.save(); err != nil {
		if req.NightExperiment {
			r.db.NightStoppedReason = "storage_failure"
		}
		rec.TraceCommitted = false
		if req.PhotoOnly || req.Refresh && (len(old.Info) > 0 || old.Photo != nil) || req.SkipPhoto && old.Photo != nil {
			rec.Status = "partial"
			rec.Info = old.Info
			rec.FactClaims = old.FactClaims
			rec.Stage = "failed"
			rec.Reason = "storage_failed"
			rec.Photo = old.Photo
			r.db.Records[id] = rec
		} else {
			r.db.Records[id] = record{Status: "failed", Stage: "failed", At: r.now().UTC(), Reason: "storage_failed", AnchorID: old.AnchorID, AnchorVersion: old.AnchorVersion, ManagedAttempted: old.ManagedAttempted, ResearchAlgorithm: old.ResearchAlgorithm, ResearchAccuracy: old.ResearchAccuracy}
		}
		fmt.Fprintln(os.Stderr, "could not save research")
		req.Trace.Error("saving", "storage_failed")
		// Do not claim unsaved new facts were persisted.
		req.Trace.Finish("failed", old.Info, photoStatusFor(old))
		return
	}
	status := rec.Status
	if rec.Stage == "failed" {
		status = "failed"
		req.Trace.Error(actualStage, rec.Reason)
	}
	req.Trace.Finish(status, rec.Info, photoStatusFor(rec))
}

func photoStatusFor(rec record) string {
	if rec.Photo != nil && validLicensedPhoto(rec.Photo) {
		return "ready"
	}
	if !rec.PhotoCheckedAt.IsZero() {
		return "not_found"
	}
	return "not_tried"
}

// samuiHouse is the legacy-compatible card filled only from verified facts.
func samuiHouse(d Detail, photo *LicensedPhoto) houses.House {
	h := houses.House{CityID: "samui", FeatureID: d.ID, Name: d.Name, Address: d.Address, Lat: &d.Lat, Lon: &d.Lon, ResearchInfo: d.Info, ResearchSources: d.Sources}
	if h.Name == "" {
		h.Name = d.Info["name"].Value
	}
	set := func(key string) *string {
		if f, ok := d.Info[key]; ok && f.Value != "" {
			v := f.Value
			return &v
		}
		return nil
	}
	h.Architect, h.Years, h.Style = set("architect"), set("years"), set("style")
	if f, ok := d.Info["purpose"]; ok && f.Value != "" {
		h.Purpose = &houses.Purpose{Now: f.Value, AI: true, Sources: []string{f.Source.URL}}
	}
	if photo != nil && validLicensedPhoto(photo) && photoNear(d.Lat, d.Lon, photo) {
		h.Photo = &houses.Photo{ID: h.ID(), Source: photo.Source, URL: houses.PhotoPath + h.ID(), Page: photo.Page, Author: photo.Author, License: photo.License, LicenseURL: photo.LicenseURL, CheckedAt: photo.CheckedAt, Usage: photo.Usage, GenerationEligible: photoGenerationEligible(photo)}
	}
	return h
}

func photoNear(lat, lon float64, p *LicensedPhoto) bool {
	if p == nil {
		return false
	}
	// 40m radius, same threshold used for Commons metadata search. Never
	// promote an old or malformed coordinate to photo evidence.
	a := (p.Lat - lat) * math.Pi / 180
	b := (p.Lon - lon) * math.Pi / 180
	h := math.Sin(a/2)*math.Sin(a/2) + math.Cos(lat*math.Pi/180)*math.Cos(p.Lat*math.Pi/180)*math.Sin(b/2)*math.Sin(b/2)
	return !math.IsNaN(h) && h >= 0 && h <= 1 && 6371000*2*math.Asin(math.Sqrt(h)) <= 40
}

// Validate cached source data as well as new research. Only Commons image
// files and explicit permissive licenses are accepted by the proxy.
func validLicensedPhoto(p *LicensedPhoto) bool {
	if p == nil {
		return false
	}
	if p.SourceSHA256 != "" || p.CaptureDate != "" {
		pin, ok := FindMskDatedPhotoPin(p.SubjectID)
		if !ok || !pin.MatchesPhoto(p) {
			return false
		}
	}
	if p.CoordinateKind != "" || p.IdentityBasis != "" || p.SourceSHA1 != "" || p.SubjectID != "" {
		if p.CoordinateKind != "building_subject" || p.IdentityBasis != "reviewed_exact_subject" || len(p.SourceSHA1) != 40 || p.SubjectID == "" {
			return false
		}
		if _, e := hex.DecodeString(p.SourceSHA1); e != nil {
			return false
		}
	}
	source, err := url.Parse(p.Source)
	if err != nil || source.Scheme != "https" || (source.Hostname() != "upload.wikimedia.org" && source.Hostname() != "thumb.wikimedia.org") || source.User != nil || source.Port() != "" || !strings.HasPrefix(source.Path, "/wikipedia/commons/") || source.Hostname() == "thumb.wikimedia.org" && (!strings.HasPrefix(source.Path, "/wikipedia/commons/thumb/") || source.RawQuery != "" || source.Fragment != "") {
		return false
	}
	page, err := url.Parse(p.Page)
	if err != nil || page.Scheme != "https" || page.Hostname() != "commons.wikimedia.org" || page.User != nil || page.Port() != "" || !strings.HasPrefix(page.Path, "/wiki/File:") {
		return false
	}
	if strings.TrimSpace(p.Author) == "" || p.CheckedAt == "" {
		return false
	}
	license, err := url.Parse(p.LicenseURL)
	if err != nil || license.Scheme != "https" || license.Hostname() != "creativecommons.org" || license.User != nil || license.Port() != "" {
		return false
	}
	path := strings.TrimSuffix(license.Path, "/")
	if _, err := time.Parse(time.RFC3339, p.CheckedAt); err != nil {
		return false
	}
	if p.Usage == houses.PhotoDisplayOnly {
		if source.RawQuery != "" || source.Fragment != "" || page.RawQuery != "" || page.Fragment != "" || license.RawQuery != "" || license.Fragment != "" {
			return false
		}
		// A separately reviewed dated original may allow derivatives, but
		// this import deliberately never authorizes generation. No generic
		// CC BY display-only expansion: the exact dated pin must match.
		if p.License == "CC BY 4.0" && p.CaptureDate != "" {
			pin, ok := FindMskDatedPhotoPin(p.SubjectID)
			return ok && pin.MatchesPhoto(p) && path == "/licenses/by/4.0"
		}
		switch p.License {
		case "CC BY-SA 1.0", "CC BY-SA 2.0", "CC BY-SA 2.5", "CC BY-SA 3.0", "CC BY-SA 4.0":
			return path == "/licenses/by-sa/"+strings.TrimPrefix(p.License, "CC BY-SA ")
		}
		return false
	}
	if p.Usage != "" {
		return false
	}
	switch p.License {
	case "CC0":
		return path == "/publicdomain/zero/1.0"
	case "Public domain":
		return path == "/publicdomain/mark/1.0"
	case "CC BY 2.0", "CC BY 2.5", "CC BY 3.0", "CC BY 4.0":
		return path == "/licenses/by/"+strings.TrimPrefix(p.License, "CC BY ")
	}
	return false
}

func photoGenerationEligible(p *LicensedPhoto) *bool {
	if p != nil && p.Usage == houses.PhotoDisplayOnly {
		eligible := false
		return &eligible
	}
	return nil
}

// HouseByID resolves only the city-specific map identifier and never an SPB address.
func (m *Map) HouseByID(id string) (houses.House, bool) {
	feature, ok := m.samuiHouses[id]
	city := "samui"
	if !ok && m.research != nil {
		m.research.mu.Lock()
		k := m.research.photoIDs[id]
		m.research.mu.Unlock()
		city, feature, ok = strings.Cut(k, "/")
	}
	if !ok {
		if pinned, exists := mskDatedPhotoFeatureByHouseID(id); exists {
			city, feature, ok = "msk", pinned, true
		}
	}
	if !ok {
		if pinned, exists := m.curatedLandmarkHouseIDs[id]; exists {
			if p, found := m.curatedLandmarkPins[pinned]; found {
				city, feature, ok = p.City, p.FeatureID, true
			}
		}
	}
	if !ok {
		return houses.House{}, false
	}
	d, ok := m.Detail(city, feature)
	if !ok {
		return houses.House{}, false
	}
	h, ok := d.House.(houses.House)
	return h, ok && h.ID() == id
}
func (m *Map) Photo(id string) (*houses.Photo, bool) {
	h, ok := m.HouseByID(id)
	return h.Photo, ok && h.Photo != nil
}

// HouseFeed is a bounded, deterministic read-only list of previously verified
// cards. A feature with only OSM metadata or a failed lookup is not a result.
func (m *Map) HouseFeed(city string, offset, limit int) ([]houses.House, int, *int) {
	if MetroCity(city) {
		return m.metroFeed(city, offset, limit)
	}
	found := make([]houses.House, 0)
	if city != "samui" || m.research == nil && m.unified == nil {
		return found, 0, nil
	}
	type candidate struct {
		id string
		at time.Time
	}
	candidates := []candidate{}
	r := m.research
	if r != nil {
		r.mu.Lock()
		for key, rec := range r.db.Records {
			id, ok := strings.CutPrefix(key, "samui/")
			if ok && (rec.Status == "partial" || rec.Status == "known" || rec.PhotoOnly || rec.Refresh || len(rec.FactClaims) > 0) && (len(rec.Info) > 0 || len(rec.FactClaims) > 0 || rec.Photo != nil && validLicensedPhoto(rec.Photo)) {
				if f, exists := m.Feature(city, id); exists && (m.uniqueFeature(f) || rec.AnchorID != "" && m.validBuildingAnchor(city, id, rec.AnchorID, rec.AnchorVersion)) && (len(rec.Info) > 0 || len(rec.FactClaims) > 0 || photoNear(f.center[1], f.center[0], rec.Photo)) {
					candidates = append(candidates, candidate{id, rec.At})
				}
			}
		}
		r.mu.Unlock()
	}
	known := map[string]bool{}
	for _, c := range candidates {
		known[c.id] = true
	}
	for _, c := range m.additionalFeed(city) {
		if !known[c.id] {
			candidates = append(candidates, candidate{c.id, c.at})
		}
	}
	sort.Slice(candidates, func(i, j int) bool {
		if candidates[i].at.Equal(candidates[j].at) {
			return candidates[i].id < candidates[j].id
		}
		return candidates[i].at.After(candidates[j].at)
	})
	total := len(candidates)
	offset = min(max(offset, 0), total)
	end := min(offset+min(max(limit, 1), 100), total)
	for _, c := range candidates[offset:end] {
		if d, ok := m.Detail(city, c.id); ok {
			if h, ok := d.House.(houses.House); ok {
				found = append(found, h)
			}
		}
	}
	var next *int
	if end < total {
		next = &end
	}
	return found, total, next
}
