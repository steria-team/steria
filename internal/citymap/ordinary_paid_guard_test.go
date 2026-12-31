package citymap

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"
	"time"
)

func TestNightOrdinaryCityPaidAdmissionAndFreePhoto(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	t.Setenv("MAP_YANDEX_PHOTO_DISCOVERY_ENABLED", "true")
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	metro := t.TempDir()
	src := filepath.Join(metro, "msk.geojson")
	raw := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-way-128945764","geometry":{"type":"Point","coordinates":[37.61,55.75]},"properties":{"name":"Example Building","address":"Тверская улица 10","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/128945764"}}]}`
	if err = os.WriteFile(src, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err = BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: metro, Snapshot: "2026-12-26T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err = m.EnableMetropolises(metro); err != nil {
		t.Fatal(err)
	}
	calls := make(chan ResearchRequest, 8)
	if err = m.EnableFullResearch(t.TempDir(), 20, 10, func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls <- req
		return ResearchResult{PhotoAttempted: req.PhotoOnly}, nil
	}); err != nil {
		t.Fatal(err)
	}
	m.EnableManagedRetrieval(true)
	m.EnablePurposeSearch()
	m.ConfigureMoscowResearch(true, 10)
	var current atomic.Int64
	current.Store(nightDeadline.Add(-time.Second).UnixNano())
	m.research.now = func() time.Time { return time.Unix(0, current.Load()).UTC() }
	// A stopped experiment still pauses ordinary paid admissions, and
	// denial never mutates prior reservations, trace, counters or journal.
	r := m.research
	r.db.NightStoppedReason = "test_stopped"
	if err = r.save(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(r.filename)
	if err != nil {
		t.Fatal(err)
	}
	const samui = "samui-osm-way-179791388"
	const site = "samui-osm-way-528060872"
	const msk = "msk-osm-way-128945764"
	for _, owner := range []bool{false, true} {
		d, code, err := m.StartAlgorithmAccuracy(context.Background(), "samui", samui, "person", owner, "classic", "")
		if code != 429 || err != nil || d.Reason != "night_experiment_active" {
			t.Fatal("classic bypass", d, code, err)
		}
		d, code, err = m.StartPurpose("samui", samui, "person", owner)
		if code != 429 || err != nil || d.PurposeReason != "night_experiment_active" {
			t.Fatal("city purpose bypass", d, code, err)
		}
	}
	d, code, err := m.StartAlgorithmAccuracy(context.Background(), "samui", site, "owner", true, "managed", "strict")
	if code != 429 || err != nil || d.Reason != "night_experiment_active" {
		t.Fatal("managed bypass", d, code, err)
	}
	d, code, err = m.StartAlgorithmAccuracy(context.Background(), "msk", msk, "owner", true, "managed", "strict")
	if code != 429 || err != nil || d.Reason != "night_experiment_active" {
		t.Fatal("old Moscow bypass", d, code, err)
	}
	d, code, err = m.StartYandexPhoto("msk", msk, "owner", true)
	if code != 429 || err != nil || d.PhotoReason != "night_experiment_active" {
		t.Fatal("old paid image discovery bypass", d, code, err)
	}
	after, err := os.ReadFile(r.filename)
	if err != nil || !reflect.DeepEqual(before, after) || len(calls) != 0 {
		t.Fatal("guard mutated ledger or started provider", err)
	}
	if _, code, _ := m.StartNightResearch("samui", site, "owner", true, "strict"); code != 503 {
		t.Fatal("stopped ledger was bypassed", code)
	}
	// Explicit owner free photo remains eligible; no paid discovery permission.
	if d, code, err := m.StartPhoto("samui", samui, "owner", true); code != 202 || err != nil {
		t.Fatal("free photo blocked", d, code, err)
	}
	select {
	case req := <-calls:
		if !req.PhotoOnly || req.AllowYandexPhotoDiscovery || req.NightExperiment {
			t.Fatal("free photo promoted to paid", req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("free mock not invoked")
	}
	wait := func(k string) {
		t.Helper()
		until := time.Now().Add(2 * time.Second)
		for r.readKey(k).Status == "researching" && time.Now().Before(until) {
			time.Sleep(time.Millisecond)
		}
		if r.readKey(k).Status == "researching" {
			t.Fatal("worker did not finish")
		}
	}
	wait(photoKey("samui", samui))
	// The old Moscow route is usable again exactly at the deadline, but
	// the explicit experimental route remains stopped.
	current.Store(nightDeadline.UnixNano())
	d, code, err = m.StartAlgorithmAccuracy(context.Background(), "msk", msk, "owner", true, "managed", "strict")
	if code != 202 || err != nil {
		t.Fatal("ordinary post-cutoff unavailable", d, code, err)
	}
	select {
	case req := <-calls:
		if req.NightExperiment || req.PhotoOnly || !req.Managed {
			t.Fatal(req)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("mock not invoked")
	}
	wait(key("msk", msk))
	if m.NightProgress().StoppedReason != "test_stopped" {
		t.Fatal("night ledger reset")
	}
	if _, code, _ := m.StartAlgorithmAccuracy(context.Background(), "msk", msk, "owner", true, "managed", "strict"); code != 200 {
		t.Fatal("cached status changed", code)
	}
	if len(calls) != 0 {
		t.Fatal("duplicate paid work")
	}
}
