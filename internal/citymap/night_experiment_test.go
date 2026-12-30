package citymap

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func nightTestClock() time.Time { return nightDeadline.Add(-time.Hour) }
func nightTestResearch(t *testing.T) *Research {
	t.Helper()
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	return &Research{now: nightTestClock, slots: make(chan struct{}, 2), db: journal{Records: map[string]record{}, MoscowReservations: map[string]bool{}, MoscowPhotoReservations: map[string]bool{}, PilotReservations: map[string]bool{}, NightAttempts: map[string]NightAttempt{}}}
}
func TestNightEnvelopeLedger(t *testing.T) {
	r := nightTestResearch(t)
	id := "msk-osm-way-128945764"
	r.db.MoscowReservations[key("msk", id)] = true
	if s, _, _ := r.nightTotalsLocked(); s != 3000 {
		t.Fatal(s)
	}
	r.db.MoscowReservations[key("msk", "msk-osm-way-49494822")] = true
	if s, _, _ := r.nightTotalsLocked(); s != 6000 {
		t.Fatal(s)
	}
	delete(r.db.MoscowReservations, key("msk", "msk-osm-way-49494822"))
	if got := r.nightCheckLocked("msk", id, "strict"); got != "night_already_reserved" {
		t.Fatal(got)
	}
	if got := r.nightCheckLocked("msk", id, "expanded"); got != "" {
		t.Fatal(got)
	}
	r.nightReserveLocked("msk", id, "expanded", "trace")
	if s, _, b := r.nightTotalsLocked(); s != 7000 || !b {
		t.Fatal(s, b)
	}
	if got := r.nightCheckLocked("msk", id, "balanced"); got != "night_busy" {
		t.Fatal(got)
	}
	r.nightFinishLocked("msk", id, "expanded", "partial", false)
	if got := r.nightCheckLocked("msk", id, "expanded"); got != "night_already_reserved" {
		t.Fatal(got)
	}
	if got := r.nightCheckLocked("msk", "random", "balanced"); got != "night_not_in_cohort" {
		t.Fatal(got)
	}
	r.nightReserveLocked("msk", id, "balanced", "trace2")
	r.recoverNightLocked()
	if r.db.NightStoppedReason != "interrupted_unknown" {
		t.Fatal(r.db)
	}
	if got := r.nightCheckLocked("msk", id, "photo"); got != "night_stopped" {
		t.Fatal(got)
	}
	if s, _, b := r.nightTotalsLocked(); s != 11000 || b {
		t.Fatal(s, b)
	}
}
func TestNightHardCapsAndExpiry(t *testing.T) {
	r := nightTestResearch(t)
	id := "msk-osm-way-128945764"
	r.db.NightAttempts["simulated completed"] = NightAttempt{Kind: "strict", Reserved: nightSearchLimit - 3999, Status: "known"}
	if got := r.nightCheckLocked("msk", id, "balanced"); got != "night_budget" {
		t.Fatal(got)
	}
	delete(r.db.NightAttempts, "simulated completed")
	r.db.NightAttempts["draw"] = NightAttempt{Kind: "geometry", Reserved: nightDrawingLimit - nightGeometryReserve + 1, Status: "known"}
	if got := r.nightCheckLocked("bangkok", "bangkok-osm-way-231293478", "geometry"); got != "night_budget" {
		t.Fatal(got)
	}
	r.now = func() time.Time { return nightDeadline }
	if got := r.nightCheckLocked("msk", id, "balanced"); got != "night_deadline" {
		t.Fatal(got)
	}
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "false")
	if got := r.nightCheckLocked("msk", id, "balanced"); got != "night_disabled" {
		t.Fatal(got)
	}
}
func TestNightActualSamuiOwnerSequentialFailedStop(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	dir := filepath.Join("..", "..", "map-data")
	m, e := Load(dir, nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	path := t.TempDir()
	if e = m.EnableFullResearch(path, 20, 3, func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		n := calls.Add(1)
		if !req.NightExperiment || req.Scope != "site" || !req.SkipPhoto || req.Accuracy != "balanced" && req.Accuracy != "expanded" {
			t.Error(req)
		}
		if n == 1 {
			started <- struct{}{}
			<-release
			return ResearchResult{Facts: map[string]Fact{"purpose": {Value: "Hotel", Source: Source{URL: "https://example.org/hotel"}, Confidence: "ai_found"}}}, nil
		}
		return ResearchResult{}, errors.New("mock provider quota error")
	}); e != nil {
		t.Fatal(e)
	}
	m.EnableManagedRetrieval(true)
	m.research.now = nightTestClock
	id := "samui-osm-way-528060872"
	if _, code, _ := m.StartNightResearch("samui", id, "visitor", false, "balanced"); code != 403 {
		t.Fatal(code)
	}
	if _, code, e := m.StartNightResearch("samui", id, "owner", true, "balanced"); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	<-started
	if _, code, _ := m.StartNightResearch("samui", id, "owner", true, "expanded"); code != 429 {
		t.Fatal(code)
	}
	if p := m.NightProgress(); p.SearchReserved != 7000 || !p.Busy {
		t.Fatal(p)
	}
	close(release)
	for i := 0; i < 300 && m.NightProgress().Busy; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	if _, code, e := m.StartNightResearch("samui", id, "owner", true, "expanded"); code != 202 || e != nil {
		t.Fatal(code, e, m.NightProgress())
	}
	for i := 0; i < 300 && m.NightProgress().Busy; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	p := m.NightProgress()
	if p.SearchReserved != 11000 || p.StoppedReason == "" || calls.Load() != 2 {
		t.Fatal(p, calls.Load())
	}
	if _, code, _ := m.StartNightResearch("samui", id, "owner", true, "strict"); code != 503 {
		t.Fatal(code)
	}
	if e = m.EnableFullResearch(path, 20, 3, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		t.Fatal("unexpected replay")
		return ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	if p = m.NightProgress(); p.SearchReserved != 11000 || p.StoppedReason == "" {
		t.Fatal(p)
	}
}

func TestNightActualCohortIdentities(t *testing.T) {
	pack := os.Getenv("METRO_REAL_PACK_DIR")
	if pack == "" {
		t.Skip("actual pack missing")
	}
	m, e := Load(filepath.Join("..", "..", "map-data"), nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(pack); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableOSMEnrichment(filepath.Join("..", "..", "map-data")); e != nil {
		t.Fatal(e)
	}
	counts := map[string]int{}
	total := map[string]int{}
	for k := range nightCohort {
		city, id, _ := strings.Cut(k, "/")
		total[city]++
		d, ok := m.EnrichedDetail(city, id)
		if !ok {
			t.Fatal("missing pinned feature", k)
		}
		req, _, reason := m.nightIdentity(city, id, d)
		if reason != "" {
			t.Log("abstain", k, reason)
			continue
		}
		if req.ID != id || req.City != city || req.Scope != "building" && req.Scope != "site" {
			t.Fatal(req)
		}
		counts[city]++
	}
	t.Log("exact cohort eligible", counts, "of", total)
	if counts["msk"] < 15 || counts["samui"] < 20 {
		t.Fatal(counts)
	}
}

func TestNightBatchSequentialStopsAtFailureAndNeverReplays(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	dir := filepath.Join("..", "..", "map-data")
	m, e := Load(dir, nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	path := t.TempDir()
	var count, active atomic.Int32
	started := make(chan struct{}, 1)
	release := make(chan struct{})
	if e = m.EnableFullResearch(path, 20, 3, func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		if active.Add(1) != 1 {
			t.Error("concurrent night calls")
		}
		defer active.Add(-1)
		switch count.Add(1) {
		case 1:
			started <- struct{}{}
			<-release
			return ResearchResult{}, nil
		case 2:
			return ResearchResult{}, errors.New("mock quota error")
		default:
			t.Error("unexpected third paid operation")
			return ResearchResult{}, nil
		}
	}); e != nil {
		t.Fatal(e)
	}
	m.EnableManagedRetrieval(true)
	m.research.now = nightTestClock
	items := []NightBatchItem{{City: "samui", FeatureID: "samui-osm-way-528060872", Kind: "balanced"}, {City: "samui", FeatureID: "samui-osm-way-532567859", Kind: "expanded"}, {City: "samui", FeatureID: "samui-osm-way-169729083", Kind: "strict"}}
	if _, code, _ := m.StartNightBatch("visitor", false, items); code != 403 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartNightBatch("owner", true, append(items, items...)); code != 400 {
		t.Fatal(code)
	}
	if _, code, e := m.StartNightBatch("owner", true, items); code != 202 || e != nil {
		t.Fatal(code, e)
	}
	<-started
	if _, code, _ := m.StartNightResearch("samui", items[2].FeatureID, "owner", true, "expanded"); code != 429 {
		t.Fatal(code)
	}
	close(release)
	for i := 0; i < 400 && m.NightProgress().Busy; i++ {
		time.Sleep(10 * time.Millisecond)
	}
	p := m.NightProgress()
	if p.Batch == nil || p.Batch.Status != "stopped" || p.Batch.Items[2].Status != "pending" || count.Load() != 2 || p.SearchReserved != 11000 || p.StoppedReason == "" {
		t.Fatal(p, count.Load())
	}
	if e = m.EnableFullResearch(path, 20, 3, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		t.Fatal("night batch replay")
		return ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	if p = m.NightProgress(); p.Batch == nil || p.Batch.Status != "stopped" || p.SearchReserved != 11000 {
		t.Fatal(p)
	}
}

func TestNightGeometryCanaryExclusiveReserveAndDeadline(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	data := t.TempDir()
	src := filepath.Join(data, "gpo.geojson")
	raw := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"bangkok-osm-way-231293478","geometry":{"type":"Point","coordinates":[100.5152,13.7271]},"properties":{"name":"ไปรษณีย์กลาง","address":"1160, ถนนเจริญกรุง, 10500","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/231293478"}}]}`
	if e := os.WriteFile(src, []byte(raw), 0600); e != nil {
		t.Fatal(e)
	}
	if e := BuildMetroPack(PackBuildOptions{City: "bangkok", Input: src, OutputDir: data, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	journalDir := t.TempDir()
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(data); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(journalDir, 20, 3, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
			panic("drawing reservation is not provider access")
		}); e != nil {
			t.Fatal(e)
		}
		m.research.now = nightTestClock
		return m
	}
	m := open()
	if got := m.NightGeometryAvailability(); got != "" {
		t.Fatal(got)
	}
	if e := m.ReserveNightDrawing("msk", "msk-osm-relation-3062892", "geometry"); e == nil {
		t.Fatal("wrong canary accepted")
	}
	m.research.now = func() time.Time { return nightDeadline.Add(-15 * time.Minute) }
	if got := m.NightGeometryAvailability(); got != "night_deadline" {
		t.Fatal(got)
	}
	if e := m.ReserveNightDrawing("bangkok", "bangkok-osm-way-231293478", "geometry"); e == nil {
		t.Fatal("late reservation accepted")
	}
	if p := m.NightProgress(); p.DrawingReserved != 0 {
		t.Fatal(p)
	}
	m.research.now = nightTestClock
	if e := m.ReserveNightDrawing("bangkok", "bangkok-osm-way-231293478", "geometry"); e != nil {
		t.Fatal(e)
	}
	if p := m.NightProgress(); p.DrawingReserved != 110000 || !p.Busy {
		t.Fatal(p)
	}
	if e := m.ReserveNightDrawing("bangkok", "bangkok-osm-way-231293478", "geometry"); e == nil {
		t.Fatal("duplicate accepted")
	}
	m.FinishNightDrawing("bangkok", "bangkok-osm-way-231293478", "geometry", false)
	p := m.NightProgress()
	if p.DrawingReserved != 110000 || p.Busy || p.StoppedReason == "" {
		t.Fatal(p)
	}
	m.Close()
	m = open()
	defer m.Close()
	if p = m.NightProgress(); p.DrawingReserved != 110000 || p.StoppedReason == "" {
		t.Fatal(p)
	}
	if e := m.ReserveNightDrawing("bangkok", "bangkok-osm-way-231293478", "geometry"); e == nil {
		t.Fatal("failed reservation replayed")
	}
}

// Upgrade from the existing 0.21 ledger with completed search and approximate
// operations. The canary must preserve both pools and old legacy reservations.
func TestNightGeometryUpgradeRetainsExistingReservations(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	data := t.TempDir()
	src := filepath.Join(data, "gpo.geojson")
	if e := os.WriteFile(src, []byte(`{"type":"FeatureCollection","features":[{"type":"Feature","id":"bangkok-osm-way-231293478","geometry":{"type":"Point","coordinates":[100.5152,13.7271]},"properties":{"name":"ไปรษณีย์กลาง","address":"1160, ถนนเจริญกรุง, 10500","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/231293478"}}]}`), 0600); e != nil {
		t.Fatal(e)
	}
	if e := BuildMetroPack(PackBuildOptions{City: "bangkok", Input: src, OutputDir: data, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	root := t.TempDir()
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(data); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(root, 20, 3, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) { panic("no paid calls") }); e != nil {
			t.Fatal(e)
		}
		m.research.now = nightTestClock
		return m
	}
	m := open()
	// Use same durable journal schema as 0.21 with completed existing attempts.
	r := m.research
	r.mu.Lock()
	r.db.MoscowReservations[key("msk", "msk-osm-way-128945764")] = true
	r.db.MoscowReservations[key("msk", "msk-osm-way-49494822")] = true
	r.nightReserveLocked("samui", "samui-osm-way-528060872", "balanced", "trace-old")
	r.nightFinishLocked("samui", "samui-osm-way-528060872", "balanced", "partial", false)
	r.nightReserveLocked("msk", "msk-osm-relation-5371132", "approximate", "")
	r.nightFinishLocked("msk", "msk-osm-relation-5371132", "approximate", "completed", false)
	if e := r.save(); e != nil {
		r.mu.Unlock()
		t.Fatal(e)
	}
	r.mu.Unlock()
	m.Close()
	m = open()
	if p := m.NightProgress(); p.SearchReserved != 10000 || p.DrawingReserved != 5000 || p.Busy || p.StoppedReason != "" {
		t.Fatal(p)
	}
	if e := m.ReserveNightDrawing("bangkok", "bangkok-osm-way-231293478", "geometry"); e != nil {
		t.Fatal(e)
	}
	if p := m.NightProgress(); p.SearchReserved != 10000 || p.DrawingReserved != 115000 || !p.Busy {
		t.Fatal(p)
	}
	m.FinishNightDrawingStorageFailure("bangkok", "bangkok-osm-way-231293478", "geometry")
	m.Close()
	m = open()
	defer m.Close()
	p := m.NightProgress()
	if p.SearchReserved != 10000 || p.DrawingReserved != 115000 || p.Busy || p.StoppedReason != "storage_failure" || len(p.Attempts) != 3 || p.Attempts[nightKey("bangkok", "bangkok-osm-way-231293478", "geometry")].Reason != "storage_failure" {
		t.Fatal(p)
	}
	if e := m.ReserveNightDrawing("bangkok", "bangkok-osm-way-231293478", "geometry"); e == nil {
		t.Fatal("duplicate reservation")
	}
}
