package citymap

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

const fixture = `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-123","geometry":{"type":"Polygon","coordinates":[[[99.99,9.5],[100.01,9.5],[100.01,9.52],[99.99,9.52],[99.99,9.5]],[[99.995,9.505],[100.005,9.505],[100.005,9.515],[99.995,9.515],[99.995,9.505]]]},"properties":{"name":"Test Building","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/123"}},{"type":"Feature","id":"samui-osm-way-124","geometry":{"type":"Point","coordinates":[100.01,9.51]},"properties":{"source":"OpenStreetMap"}}]}`

func loadFixture(t *testing.T) *Map {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}
func TestMapAndContainment(t *testing.T) {
	m := loadFixture(t)
	if len(m.Cities()) != 2 || !m.Cities()[1].Footprints {
		t.Fatal(m.Cities())
	}
	b := Bounds{99.98, 9.49, 100.02, 9.53}
	if len(m.Features("samui", b, 17).Features) != 2 || len(m.Features("spb", b, 17).Features) != 0 || len(m.Features("samui", b, 13).Features) != 0 {
		t.Fatal("wrong bbox/city/zoom")
	}
	f, _ := m.Feature("samui", "samui-osm-way-123")
	if !f.includes(99.992, 9.502) || f.includes(100, 9.51) {
		t.Fatal("hole/containment")
	}
	if _, ok := m.Feature("spb", f.ID); ok {
		t.Fatal("cross-city")
	}
}
func TestResearchDedupAndRestart(t *testing.T) {
	m := loadFixture(t)
	dir := t.TempDir()
	var calls atomic.Int32
	gate := make(chan struct{})
	fn := func(context.Context, string, string, string) (map[string]Fact, error) {
		calls.Add(1)
		<-gate
		return map[string]Fact{"architect": {Value: "Architect", Source: Source{URL: "https://example.org"}, CheckedAt: "2026"}}, nil
	}
	if err := m.EnableResearch(dir, 1, 1, fn); err != nil {
		t.Fatal(err)
	}
	id := "samui-osm-way-123"
	if d, _ := m.Detail("samui", id); d.Status != "metadata_only" || calls.Load() != 0 {
		t.Fatal(d)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, ""); code != 401 {
		t.Fatal(code)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "user"); code != 202 {
		t.Fatal(code)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "other"); code != 202 {
		t.Fatal(code)
	}
	if d, ok := m.Detail("samui", "samui-osm-way-124"); !ok || d.Reason != "unidentified_building" || d.Status != "metadata_only" || len(d.Info) != 0 {
		t.Fatal(d)
	}
	if d, code, _ := m.Start(context.Background(), "samui", "samui-osm-way-124", "user"); code != 200 || d.Reason != "unidentified_building" {
		t.Fatal(d, code)
	}
	close(gate)
	deadline := time.Now().Add(time.Second)
	for {
		d, _ := m.Detail("samui", id)
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if calls.Load() != 1 {
		t.Fatal(calls.Load())
	}
	m2 := loadFixture(t)
	if err := m2.EnableResearch(dir, 1, 1, fn); err != nil {
		t.Fatal(err)
	}
	if d, code, _ := m2.Start(context.Background(), "samui", id, "other"); code != 200 || d.Status != "partial" || d.Info["architect"].Value != "Architect" || d.Info["architect"].Source.URL != "https://example.org" || d.Info["architect"].CheckedAt != "2026" {
		t.Fatal(d, code)
	}
}

func TestBrokenCityDoesNotDisableOtherCity(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "spb.geojson"), []byte(`{"type":"FeatureCollection","features":[`), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(fixture), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir, nil)
	if err == nil || m == nil {
		t.Fatal("expected recoverable corrupt snapshot error")
	}
	if !m.Cities()[1].Footprints || m.Cities()[0].Footprints {
		t.Fatal(m.Cities())
	}
	if n := len(m.Features("samui", Bounds{99.98, 9.49, 100.02, 9.53}, 17).Features); n != 2 {
		t.Fatal(n)
	}
}

func TestCompressedDiskGeometryMatchesMemory(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "samui.geojson.gz"))
	if err != nil {
		t.Fatal(err)
	}
	z := gzip.NewWriter(f)
	if _, err := z.Write([]byte(fixture)); err != nil {
		t.Fatal(err)
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	m, err := Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	disk, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer disk.Close()
	b := Bounds{99.98, 9.49, 100.02, 9.53}
	a, _ := json.Marshal(m.Features("samui", b, 17))
	got, _ := json.Marshal(disk.Features("samui", b, 17))
	if !bytes.Equal(a, got) {
		t.Fatalf("disk geometry changed: %s / %s", a, got)
	}
	feature, _ := disk.Feature("samui", "samui-osm-way-123")
	if feature.bytes == 0 || feature.Geometry.Coordinates != nil {
		t.Fatal("geometry still resident")
	}
}

func TestSamuiLegacyCardTextNeverBackfillsPhoto(t *testing.T) {
	m := loadFixture(t)
	dir := t.TempDir()
	id := "samui-osm-way-123"
	old := func(context.Context, string, string, string) (map[string]Fact, error) {
		return map[string]Fact{"purpose": {Value: "Hotel", Source: Source{URL: "https://hotel.example/info"}, CheckedAt: "2026-12-30T10:00:00Z"}, "years": {Value: "2010", Source: Source{URL: "https://hotel.example/info"}, CheckedAt: "2026-12-30T10:00:00Z"}}, nil
	}
	if e := m.EnableResearch(dir, 1, 1, old); e != nil {
		t.Fatal(e)
	}
	if _, status, _ := m.Start(context.Background(), "samui", id, "u"); status != 202 {
		t.Fatal(status)
	}
	wait := func(m *Map) Detail {
		until := time.Now().Add(2 * time.Second)
		for {
			d, _ := m.Detail("samui", id)
			if d.Status == "partial" {
				return d
			}
			if time.Now().After(until) {
				t.Fatal(d)
			}
			time.Sleep(time.Millisecond)
		}
	}
	d := wait(m)
	if d.PhotoStatus != "not_tried" {
		t.Fatal(d)
	}
	m = loadFixture(t)
	var calls atomic.Int32
	fn := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls.Add(1)
		return ResearchResult{}, nil
	}
	if e := m.EnableFullResearch(dir, 1, 1, fn); e != nil {
		t.Fatal(e)
	}
	// Visitor already exhausted paid quota. No opportunistic photo-only work.
	if d, code, _ := m.Start(context.Background(), "samui", id, "u"); code != 429 || d.PhotoStatus != "not_tried" || calls.Load() != 0 {
		t.Fatal(d, code)
	}
	if d, code, _ := m.StartPhoto("samui", id, "u", false); code != 403 || d.PhotoStatus != "not_tried" {
		t.Fatal(d, code)
	}
	m = loadFixture(t)
	if e := m.EnableFullResearch(dir, 1, 1, fn); e != nil {
		t.Fatal(e)
	}
	d, _ = m.Detail("samui", id)
	if d.PhotoStatus != "not_tried" || calls.Load() != 0 {
		t.Fatal(d)
	}
	feed, total, next := m.HouseFeed("samui", 0, 1)
	if total != 1 || next != nil || len(feed) != 1 || feed[0].Purpose.Now != "Hotel" || *feed[0].Years != "2010" || feed[0].FeatureID != id {
		t.Fatal(feed, total, next)
	}
}

func TestSamuiStagesAndLicensedPhotoPersist(t *testing.T) {
	m := loadFixture(t)
	dir := t.TempDir()
	id := "samui-osm-way-123"
	gate := make(chan struct{})
	step := make(chan struct{})
	fn := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		if req.PhotoOnly {
			return ResearchResult{PhotoAttempted: true, Photo: &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/Test.jpg/960px-Test.jpg", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg", Author: "Photographer", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: "2026-12-30T10:00:00Z", Lat: req.Lat, Lon: req.Lon}}, nil
		}
		if !req.SkipPhoto {
			t.Error("ordinary owner text may publish photo")
		}
		stage("research")
		stage("checking_sources")
		close(step)
		<-gate
		stage("photos")
		return ResearchResult{Facts: map[string]Fact{"architect": {Value: "Architect A", Source: Source{URL: "https://official.example"}, CheckedAt: "2026-12-30T10:00:00Z"}}, PhotoAttempted: true, Photo: &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/Test.jpg/960px-Test.jpg", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg", Author: "Photographer", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: "2026-12-30T10:00:00Z", Lat: req.Lat, Lon: req.Lon}}, nil
	}
	if err := m.EnableFullResearch(dir, 1, 1, fn); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := m.StartAuthenticated(context.Background(), "samui", id, "owner", true); code != 202 {
		t.Fatal(code)
	}
	<-step
	d, _ := m.Detail("samui", id)
	if d.Stage != "checking_sources" || d.Status != "researching" {
		t.Fatal(d)
	}
	b, err := os.ReadFile(filepath.Join(dir, "research.json"))
	if err != nil || !bytes.Contains(b, []byte(`"stage":"checking_sources"`)) {
		t.Fatal(string(b), err)
	}
	close(gate)
	deadline := time.Now().Add(2 * time.Second)
	for {
		d, _ = m.Detail("samui", id)
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if d.PhotoStatus != "not_tried" || d.House.(houses.House).Photo != nil {
		t.Fatal("text published photo", d)
	}
	if d, code, _ := m.StartPhoto("samui", id, "owner", true); code != 202 {
		t.Fatal(d, code)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		d, _ = m.Detail("samui", id)
		if d.PhotoStatus == "ready" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	// Restart proves the separately published photo, facts and stable ID survive.
	m = loadFixture(t)
	if err := m.EnableFullResearch(dir, 1, 1, fn); err != nil {
		t.Fatal(err)
	}
	d, _ = m.Detail("samui", id)
	feed, total, _ := m.HouseFeed("samui", 0, 20)
	if d.Stage != "done" || d.PhotoStatus != "ready" || total != 1 || len(feed) != 1 || feed[0].Photo == nil || feed[0].Photo.Author != "Photographer" || *feed[0].Architect != "Architect A" {
		t.Fatal(d, feed, total)
	}
	hid := feed[0].ID()
	if h, ok := m.HouseByID(hid); !ok || h.ID() != hid || h.Photo.URL != "/v1/photo/"+hid {
		t.Fatal(h, ok)
	}
	if h, ok := m.Photo(hid); !ok || h.Source == "" {
		t.Fatal(h, ok)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "u"); code != 200 {
		t.Fatal(code)
	}
}

func TestLegacyNegativeOneRefreshPersistsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	m := loadFixture(t)
	id := "samui-osm-way-123"
	if err := m.EnableResearch(dir, 5, 5, func(context.Context, string, string, string) (map[string]Fact, error) { return nil, nil }); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "first"); code != 202 {
		t.Fatal(code)
	}
	wait := func(m *Map, status string) Detail {
		deadline := time.Now().Add(2 * time.Second)
		for {
			d, _ := m.Detail("samui", id)
			if d.Status == status {
				return d
			}
			if time.Now().After(deadline) {
				t.Fatal(d)
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait(m, "not_found")
	// Model a 0.16.2 policy-2 negative, not just the oldest unversioned cache.
	m.research.mu.Lock()
	prior := m.research.db.Records[key("samui", id)]
	prior.AlgorithmVersion = 2
	m.research.db.Records[key("samui", id)] = prior
	if err := m.research.save(); err != nil {
		t.Fatal(err)
	}
	m.research.mu.Unlock()
	m = loadFixture(t)
	gate := make(chan struct{})
	var calls atomic.Int32
	fn := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		if !req.Refresh || req.PhotoOnly || !req.SkipPhoto {
			t.Errorf("incorrect refresh %+v", req)
		}
		stage("research")
		<-gate
		return ResearchResult{PhotoAttempted: true}, nil
	}
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	if d, _ := m.Detail("samui", id); d.PhotoStatus != "not_tried" || d.ResearchRefreshAvailable == nil || !*d.ResearchRefreshAvailable || calls.Load() != 0 {
		t.Fatal(d, calls.Load())
	}
	for _, u := range []string{"first", "second"} {
		if _, code, _ := m.Start(context.Background(), "samui", id, u); code != 202 {
			t.Fatal(code)
		}
	}
	close(gate)
	d := wait(m, "not_found")
	if d.ResearchAlgorithmVersion != researchAlgorithmVersion || d.ResearchRefreshAvailable == nil || *d.ResearchRefreshAvailable || d.PhotoStatus != "not_tried" || calls.Load() != 1 {
		t.Fatal(d, calls.Load())
	}
	m = loadFixture(t)
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "other"); code != 200 || calls.Load() != 1 {
		t.Fatal(code, calls.Load())
	}
}

func TestLegacyPartialEnrichmentKeepsVerifiedFacts(t *testing.T) {
	m := loadFixture(t)
	dir := t.TempDir()
	id := "samui-osm-way-123"
	if err := m.EnableResearch(dir, 5, 5, func(context.Context, string, string, string) (map[string]Fact, error) {
		return map[string]Fact{"purpose": {Value: "Hotel", Source: Source{URL: "https://official.example"}, CheckedAt: "2026-12-30T10:00:00Z"}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "u"); code != 202 {
		t.Fatal(code)
	}
	wait := func(m *Map, status string) Detail {
		deadline := time.Now().Add(2 * time.Second)
		for {
			d, _ := m.Detail("samui", id)
			if d.Status == status {
				return d
			}
			if time.Now().After(deadline) {
				t.Fatal(d)
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait(m, "partial")
	m = loadFixture(t)
	var calls atomic.Int32
	fn := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		if req.PhotoOnly {
			return ResearchResult{PhotoAttempted: true}, nil
		}
		if !req.Refresh || !req.SkipPhoto {
			t.Errorf("incorrect refresh %+v", req)
		}
		return ResearchResult{Facts: map[string]Fact{
			"purpose": (Fact{Value: "Restaurant", Source: Source{URL: "https://other.example"}, CheckedAt: "2026-12-30T11:00:00Z"}).WithProvenance(false),
			"years":   (Fact{Value: "2010", Source: Source{URL: "https://other.example"}, CheckedAt: "2026-12-30T11:00:00Z"}).WithProvenance(false),
		}}, nil
	}
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "u"); code != 202 {
		t.Fatal(code)
	}
	d := wait(m, "partial")
	if d.PhotoStatus != "not_tried" || d.Info["purpose"].Value != "Hotel" || !d.Info["purpose"].IsVerified() || d.Info["years"].Value != "2010" || d.Info["years"].IsVerified() || d.ResearchRefreshAvailable == nil || *d.ResearchRefreshAvailable || d.ResearchAlgorithmVersion != researchAlgorithmVersion || calls.Load() != 1 {
		t.Fatal(d, calls.Load())
	}
	if _, code, _ := m.Start(context.Background(), "samui", id, "u"); code != 200 {
		t.Fatal(code)
	}

	m = loadFixture(t)
	if err := m.EnableFullResearch(dir, 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	if d, code, _ := m.Start(context.Background(), "samui", id, "other"); code != 200 || d.Info["years"].IsVerified() || calls.Load() != 1 {
		t.Fatal(d, code, calls.Load())
	}
	feed, total, _ := m.HouseFeed("samui", 0, 20)
	if total != 1 || len(feed) != 1 || feed[0].ResearchInfo["years"].Confidence != "ai_found" || feed[0].ResearchInfo["purpose"].Confidence != "verified" {
		t.Fatal(feed, total)
	}
}

func TestManagedOwnerSelectionPrecisionAndCache(t *testing.T) {
	m := loadFixture(t)
	dir := t.TempDir()
	id := "samui-osm-way-123"
	var calls atomic.Int32
	gate := make(chan struct{})
	fn := func(_ context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls.Add(1)
		if !req.Managed || req.Accuracy != "strict" || !req.Refresh {
			t.Errorf("wrong request: %+v", req)
		}
		stage("searching_web")
		<-gate
		stage("reading_sources")
		req.Trace.Retrieval(TraceRetrieval{Language: "en", Query: "Test Building Koh Samui", Status: "completed", DurationMS: 10, Results: []TraceRetrievalResult{{URL: "https://example.org/?secret=hidden", Decision: "selected", Reason: "source_evidence_selected"}}})
		stage("extracting")
		return ResearchResult{Facts: map[string]Fact{"purpose": (Fact{Value: "Hotel", Source: Source{URL: "https://example.org"}}).WithProvenance(true)}}, nil
	}
	if err := m.EnableFullResearch(dir, 2, 1, fn); err != nil {
		t.Fatal(err)
	}
	m.research.db.Records[key("samui", id)] = record{Status: "partial", Stage: "done", AlgorithmVersion: researchAlgorithmVersion, PhotoCheckedAt: time.Now(), Info: map[string]Fact{"years": (Fact{Value: "1990", Source: Source{URL: "https://example.org"}}).WithProvenance(true)}, At: time.Now()}
	if e := m.research.save(); e != nil {
		t.Fatal(e)
	}
	if m.Quota("owner", true).ManagedRetrievalAvailable {
		t.Fatal("default enabled")
	}
	if d, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "strict"); c != 503 || d.Reason != "managed_retrieval_disabled" {
		t.Fatal(d, c)
	}
	m.EnableManagedRetrieval(true)
	if !m.Quota("owner", true).ManagedRetrievalAvailable || m.Quota("visitor", false).ManagedRetrievalAvailable {
		t.Fatal("quota flag")
	}
	if d, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "visitor", false, "managed", "strict"); c != 403 || d.Reason != "managed_retrieval_owner_only" {
		t.Fatal(d, c)
	}
	if d, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "loose"); c != 400 || d.Reason != "unsupported_research_accuracy" {
		t.Fatal(d, c)
	}
	if _, c, _ := m.Start(context.Background(), "samui", id, "visitor"); c != 200 || calls.Load() != 0 {
		t.Fatal(c, calls.Load())
	}
	d, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "strict")
	if c != 202 || d.ResearchAlgorithm != "managed" || d.ResearchAccuracy != "strict" {
		t.Fatal(d, c)
	}
	if d, c, _ := m.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "expanded"); c != 202 || d.ResearchAccuracy != "strict" {
		t.Fatal(d, c)
	}
	close(gate)
	deadline := time.Now().Add(time.Second)
	for {
		d, _ = m.Detail("samui", id)
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if d.Info["years"].Value != "1990" || d.Info["purpose"].Value != "Hotel" || d.ManagedRefreshAvailable || calls.Load() != 1 {
		t.Fatal(d, calls.Load())
	}
	p, _ := m.TraceList("samui", id, 0, 10)
	trace, _ := m.TraceDetail("samui", id, p.Runs[0].RunID)
	if trace.ResearchAccuracy != "strict" || trace.ResearchAlgorithm != "managed" || len(trace.Retrieval) != 1 || trace.Retrieval[0].Results[0].URL != "https://example.org/" {
		t.Fatal(trace)
	}
	restarted := loadFixture(t)
	if err := restarted.EnableFullResearch(dir, 2, 1, fn); err != nil {
		t.Fatal(err)
	}
	restarted.EnableManagedRetrieval(true)
	if d, c, _ := restarted.StartAlgorithmAccuracy(context.Background(), "samui", id, "owner", true, "managed", "expanded"); c != 200 || d.ResearchAccuracy != "strict" || calls.Load() != 1 {
		t.Fatal(d, c)
	}
	q := restarted.Quota("visitor", false)
	if *q.GlobalRemaining != 2 || *q.PersonalRemaining != 1 {
		t.Fatal(q)
	}
}
