package citymap

import (
	"context"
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
)

type Source = houses.ResearchSource
type Fact = houses.ResearchFact
type Detail struct {
	ID                       string          `json:"id"`
	City                     string          `json:"city"`
	Status                   string          `json:"status"`
	Stage                    string          `json:"stage,omitempty"`
	PhotoStatus              string          `json:"photo_status,omitempty"`
	ResearchAlgorithmVersion int             `json:"research_algorithm_version,omitempty"`
	ResearchRefreshAvailable *bool           `json:"research_refresh_available,omitempty"`
	House                    any             `json:"house,omitempty"`
	Name                     string          `json:"name,omitempty"`
	Address                  string          `json:"address,omitempty"`
	Lat                      float64         `json:"lat"`
	Lon                      float64         `json:"lon"`
	Sources                  []Source        `json:"sources"`
	Info                     map[string]Fact `json:"info,omitempty"`
	Reason                   string          `json:"reason,omitempty"`
	Quota                    *ResearchQuota  `json:"quota,omitempty"`
}
type Researcher func(context.Context, string, string, string) (map[string]Fact, error)

// ResearchRequest derives only from the selected map feature, not client input.
type ResearchRequest struct {
	City, ID, Name, Address string
	Lat, Lon                float64
	PhotoOnly               bool
	Refresh                 bool
	SkipPhoto               bool
	Trace                   *TraceRecorder
}
type LicensedPhoto struct {
	Source     string  `json:"source"`
	Page       string  `json:"page"`
	Author     string  `json:"author"`
	License    string  `json:"license"`
	LicenseURL string  `json:"license_url,omitempty"`
	CheckedAt  string  `json:"checked_at"`
	Lat        float64 `json:"lat"`
	Lon        float64 `json:"lon"`
}
type ResearchResult struct {
	Facts          map[string]Fact
	Photo          *LicensedPhoto
	PhotoAttempted bool
}
type FullResearcher func(context.Context, ResearchRequest, func(string)) (ResearchResult, error)

type record struct {
	Status           string          `json:"status"`
	Stage            string          `json:"stage,omitempty"`
	Photo            *LicensedPhoto  `json:"photo,omitempty"`
	PhotoCheckedAt   time.Time       `json:"photo_checked_at,omitzero"`
	PhotoOnly        bool            `json:"photo_only,omitempty"`
	Refresh          bool            `json:"refresh,omitempty"`
	AlgorithmVersion int             `json:"research_algorithm_version,omitempty"`
	Info             map[string]Fact `json:"info,omitempty"`
	At               time.Time       `json:"at"`
	Reason           string          `json:"reason,omitempty"`
	TraceRunID       string          `json:"trace_run_id,omitempty"`
	TraceCommitted   bool            `json:"trace_committed,omitempty"`
	TraceFinishedAt  time.Time       `json:"trace_finished_at,omitzero"`
	TraceErrorStage  string          `json:"trace_error_stage,omitempty"`
}
type journal struct {
	Version    int               `json:"version"`
	Day        string            `json:"day"`
	Total      int               `json:"total"`
	OwnerTotal int               `json:"owner_total,omitempty"`
	Users      map[string]int    `json:"users"`
	Records    map[string]record `json:"records"`
}
type Research struct {
	mu             sync.Mutex
	filename       string
	db             journal
	researcher     FullResearcher
	limit, perUser int
	slots          chan struct{}
	now            func() time.Time
	photoBackfill  bool
	policyVersion  int
	traces         *traceStore
}

const researchAlgorithmVersion = 2

func key(city, id string) string { return CityID(city) + "/" + id }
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
	// A model call could have been charged before the crash. Do not replay it
	// automatically; keep its reserved quota and require a later deliberate retry.
	for id, rec := range r.db.Records {
		if rec.Status == "researching" {
			rec.TraceCommitted = false
			if rec.PhotoOnly {
				rec.Status = "partial"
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
	return dir.Sync()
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
func (m *Map) Detail(city, id string) (Detail, bool) {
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
	if strings.TrimSpace(d.Name) == "" && strings.TrimSpace(d.Address) == "" {
		d.Reason = "unidentified_building"
		return d, true
	}
	if d.City == "samui" && !m.uniqueFeature(f) {
		d.Reason = "ambiguous_building"
		return d, true
	}
	if m.research != nil {
		rec := m.research.read(city, id)
		d.Info = normalizedFacts(rec.Info)
		d.Stage = rec.Stage
		d.Reason = rec.Reason
		if d.City == "samui" {
			d.ResearchAlgorithmVersion = rec.AlgorithmVersion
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
	name, address := strings.TrimSpace(f.Properties.Name), strings.TrimSpace(f.Properties.Address)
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
	Enabled           bool      `json:"enabled"`
	Unlimited         bool      `json:"unlimited"`
	PersonalRemaining *int      `json:"personal_remaining,omitempty"`
	GlobalRemaining   *int      `json:"global_remaining,omitempty"`
	ResetAt           time.Time `json:"reset_at"`
	Busy              bool      `json:"busy"`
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
	q := ResearchQuota{Enabled: true, Unlimited: owner, ResetAt: nextUTCReset(now), Busy: len(r.slots) == cap(r.slots)}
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
func (m *Map) StartAuthenticated(_ context.Context, city, id, user string, owner bool) (Detail, int, error) {
	d, ok := m.Detail(city, id)
	if !ok {
		return d, 404, nil
	}
	if user == "" {
		return d, 401, nil
	}
	if d.Reason == "ambiguous_building" || (d.City != "samui" && (d.Status == "known" || d.Status == "partial")) {
		return d, 200, nil
	}
	if strings.TrimSpace(d.Name) == "" && strings.TrimSpace(d.Address) == "" {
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
	r.mu.Lock()
	rec := r.db.Records[idKey]
	now := r.now().UTC()
	photoOnly := false
	refresh := refreshAvailable(d.City, rec, r.policyVersion)
	switch rec.Status {
	case "researching":
		r.mu.Unlock()
		d, _ = m.Detail(city, id)
		return d, 202, nil
	case "partial", "known":
		photoOnly = d.City == "samui" && r.photoBackfill && rec.Photo == nil && rec.PhotoCheckedAt.IsZero()
		if !photoOnly && !refresh {
			r.mu.Unlock()
			d, _ = m.Detail(city, id)
			return d, 200, nil
		}
	case "not_found":
		if !refresh && now.Sub(rec.At) < 30*24*time.Hour {
			r.mu.Unlock()
			d, _ = m.Detail(city, id)
			return d, 200, nil
		}
	case "failed":
		if now.Sub(rec.At) < 10*time.Minute {
			r.mu.Unlock()
			d, _ = m.Detail(city, id)
			return d, 200, nil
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

	req := ResearchRequest{City: d.City, ID: d.ID, Name: d.Name, Address: d.Address, Lat: d.Lat, Lon: d.Lon, PhotoOnly: photoOnly, Refresh: refresh, SkipPhoto: !photoOnly && (rec.Photo != nil || !rec.PhotoCheckedAt.IsZero())}
	req.Trace = r.traces.begin(req, r.db.Records[idKey].AlgorithmVersion, rec.Info, photoStatusFor(rec))
	pending := r.db.Records[idKey]
	pending.TraceRunID = req.Trace.ID()
	pending.TraceCommitted = false
	pending.TraceFinishedAt = time.Time{}
	pending.TraceErrorStage = ""
	r.db.Records[idKey] = pending
	if err := r.save(); err != nil {
		if !photoOnly {
			if owner {
				r.db.OwnerTotal--
			} else {
				r.db.Total--
				r.db.Users[user]--
			}
		}
		if rec.Status == "" {
			delete(r.db.Records, idKey)
		} else {
			r.db.Records[idKey] = rec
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
	d, _ = m.Detail(city, id)
	return d, 202, nil
}

// setStage records actual work transitions; no external message is accepted as a stage.
func (r *Research) setStage(id, stage string) {
	switch stage {
	case "identification", "research", "checking_sources", "photos", "saving":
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
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if req.PhotoOnly {
		req.Trace.Skip("research")
		req.Trace.Skip("checking_sources")
		req.Trace.Stage("photos")
	} else {
		req.Trace.Stage("identification")
	}
	result, err := r.researcher(ctx, req, func(stage string) { r.setStage(id, stage); req.Trace.Stage(stage) })
	actualStage := r.read(req.City, req.ID).Stage
	r.setStage(id, "saving")
	req.Trace.Stage("saving")
	now := r.now().UTC()
	if result.Photo != nil && (!validLicensedPhoto(result.Photo) || !photoNear(req.Lat, req.Lon, result.Photo)) {
		result.Photo = nil
	}
	old := r.read(req.City, req.ID)
	rec := record{Status: "partial", Stage: "done", Info: normalizedFacts(result.Facts), Photo: result.Photo, At: now, AlgorithmVersion: old.AlgorithmVersion, PhotoCheckedAt: old.PhotoCheckedAt}
	// A later text refresh cannot invalidate or replace an already checked
	// licensed photo, nor repeat a completed no-match photo lookup.
	if old.Photo != nil {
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
	} else if req.Refresh && (len(old.Info) > 0 || old.Photo != nil) {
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
	if err := r.save(); err != nil {
		rec.TraceCommitted = false
		if req.PhotoOnly || req.Refresh && (len(old.Info) > 0 || old.Photo != nil) {
			rec.Status = "partial"
			rec.Info = old.Info
			rec.Stage = "failed"
			rec.Reason = "storage_failed"
			rec.Photo = old.Photo
			r.db.Records[id] = rec
		} else {
			r.db.Records[id] = record{Status: "failed", Stage: "failed", At: r.now().UTC(), Reason: "storage_failed"}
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
		h.Photo = &houses.Photo{ID: h.ID(), Source: photo.Source, URL: houses.PhotoPath + h.ID(), Page: photo.Page, Author: photo.Author, License: photo.License, LicenseURL: photo.LicenseURL, CheckedAt: photo.CheckedAt}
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
	source, err := url.Parse(p.Source)
	if err != nil || source.Scheme != "https" || source.Hostname() != "upload.wikimedia.org" || source.User != nil || source.Port() != "" || !strings.HasPrefix(source.Path, "/wikipedia/commons/") {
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

// HouseByID resolves only the city-specific map identifier and never an SPB address.
func (m *Map) HouseByID(id string) (houses.House, bool) {
	feature, ok := m.samuiHouses[id]
	if !ok {
		return houses.House{}, false
	}
	d, ok := m.Detail("samui", feature)
	if !ok {
		return houses.House{}, false
	}
	h, ok := d.House.(houses.House)
	return h, ok
}
func (m *Map) Photo(id string) (*houses.Photo, bool) {
	h, ok := m.HouseByID(id)
	return h.Photo, ok && h.Photo != nil
}

// HouseFeed is a bounded, deterministic read-only list of previously verified
// cards. A feature with only OSM metadata or a failed lookup is not a result.
func (m *Map) HouseFeed(city string, offset, limit int) ([]houses.House, int, *int) {
	found := make([]houses.House, 0)
	if city != "samui" || m.research == nil {
		return found, 0, nil
	}
	type candidate struct {
		id string
		at time.Time
	}
	candidates := []candidate{}
	r := m.research
	r.mu.Lock()
	for key, rec := range r.db.Records {
		id, ok := strings.CutPrefix(key, "samui/")
		if ok && (rec.Status == "partial" || rec.Status == "known" || rec.PhotoOnly || rec.Refresh) && (len(rec.Info) > 0 || rec.Photo != nil && validLicensedPhoto(rec.Photo)) {
			if f, exists := m.Feature(city, id); exists && m.uniqueFeature(f) && (len(rec.Info) > 0 || photoNear(f.center[1], f.center[0], rec.Photo)) {
				candidates = append(candidates, candidate{id, rec.At})
			}
		}
	}
	r.mu.Unlock()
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
