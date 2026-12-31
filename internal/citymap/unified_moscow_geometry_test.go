package citymap

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestUnifiedPhysicalPointMatcherRealMoscowFixture(t *testing.T) {
	// DEV rank 22, exact frozen OSM relation 2861679 (ODbL), geometry
	// SHA256 95ee5cc0dea84608831b87a205710e546278f6e62b668c74662429c6eab65442.
	// Source point from Uznaĭ Moskvu's individual-building PostalAddress/
	// GeoCoordinates record for the same street, house 6-8, structure 1.
	f := &Feature{Geometry: Geometry{Type: "Polygon", Coordinates: json.RawMessage(`[[[37.6495548,55.7529176],[37.6495969,55.7528239],[37.649706,55.7528395],[37.6497688,55.7526999],[37.6501305,55.7527514],[37.6500783,55.7528674],[37.6501088,55.7528717],[37.6500945,55.7529037],[37.6500639,55.7528993],[37.6500254,55.752985],[37.6496637,55.7529335],[37.6495548,55.7529176]]]`)}}
	if err := f.prepare(); err != nil {
		t.Fatal(err)
	}
	match := unifiedPhysicalPointMatcher(f)
	if match == nil || !match(37.649927232123, 55.75286622894) || match(37.65015, 55.75288) || match(37.6495548, 55.7529176) {
		t.Fatal("point identity/edge rule")
	}
	// An interior courtyard/hole and wall are not the physical building.
	f = &Feature{Geometry: Geometry{Type: "Polygon", Coordinates: json.RawMessage(`[[[0,0],[2,0],[2,2],[0,2],[0,0]],[[0.5,0.5],[1.5,0.5],[1.5,1.5],[0.5,1.5],[0.5,0.5]]]`)}}
	if err := f.prepare(); err != nil {
		t.Fatal(err)
	}
	match = unifiedPhysicalPointMatcher(f)
	if match == nil || !match(0.2, 0.2) || match(1, 1) || match(0, 0.4) || match(0.5, 1) {
		t.Fatal("hole or edge accepted")
	}
}

func TestUnifiedMoscowPointMatcherOnlyUniqueAddressAdmission(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "msk.geojson")
	raw := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-relation-2861679","geometry":{"type":"Polygon","coordinates":[[[37.6495548,55.7529176],[37.6495969,55.7528239],[37.649706,55.7528395],[37.6497688,55.7526999],[37.6501305,55.7527514],[37.6500783,55.7528674],[37.6501088,55.7528717],[37.6500945,55.7529037],[37.6500639,55.7528993],[37.6500254,55.752985],[37.6496637,55.7529335],[37.6495548,55.7529176]]]},"properties":{"name":"Дом беседующих змей","address":"улица Воронцово Поле, 6-8 с1","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/relation/2861679"}},{"type":"Feature","id":"msk-osm-way-900001","geometry":{"type":"Polygon","coordinates":[[[37.61,55.75],[37.611,55.75],[37.611,55.751],[37.61,55.751],[37.61,55.75]]]},"properties":{"name":"Первый особняк","address":"Тверская улица, 10","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/900001"}},{"type":"Feature","id":"msk-osm-way-900002","geometry":{"type":"Polygon","coordinates":[[[37.612,55.75],[37.613,55.75],[37.613,55.751],[37.612,55.751],[37.612,55.75]]]},"properties":{"name":"Второй особняк","address":"Тверская улица, 10","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/900002"}}]}`
	if err := os.WriteFile(src, []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	if err := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-31T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	got, ok := m.unifiedTarget("msk", "msk-osm-relation-2861679", nil, nil)
	if !ok || got.reason != "" || got.req.UnifiedContainsPoint == nil || !got.req.UnifiedContainsPoint(37.649927232123, 55.75286622894) {
		t.Fatal(got, ok)
	}
	for _, id := range []string{"msk-osm-way-900001", "msk-osm-way-900002"} {
		got, ok := m.unifiedTarget("msk", id, nil, nil)
		if !ok || got.req.UnifiedContainsPoint != nil {
			t.Fatal("ambiguous address not a source-point proof", got, ok)
		}
	}
}
