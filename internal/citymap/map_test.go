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
