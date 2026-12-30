package httpapi

import (
	"github.com/steria-team/steria/internal/citymap"
	"os"
	"path/filepath"
	"testing"
)

func TestCityMapAPI(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(`{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-123","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Test","source":"OpenStreetMap"}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, index)
	if err != nil {
		t.Fatal(err)
	}
	h := New(index, nil, nil, nil, "", nil, m)
	for _, tc := range []struct {
		method, path string
		code         int
	}{{"GET", "/v1/cities", 200}, {"GET", "/v1/map/features?city=samui&bbox=99.99,9.49,100.01,9.51&zoom=17", 200}, {"GET", "/v1/map/features?city=samui&bbox=NaN,9.49,100.01,9.51&zoom=17", 400}, {"GET", "/v1/feature/samui-osm-way-123?city=samui", 200}, {"GET", "/v1/feature/samui-osm-way-123", 404}, {"POST", "/v1/feature/samui-osm-way-123/research?city=samui", 401}, {"GET", "/v1/house?city=samui&address=anything", 404}, {"GET", "/v1/suggest?city=samui&q=anything", 200}, {"GET", "/v1/suggest?city=foo&q=anything", 400}} {
		if r := request(h, tc.method, tc.path, ""); r.Code != tc.code {
			t.Errorf("%s: got %d want %d, %s", tc.path, r.Code, tc.code, r.Body)
		}
	}
}

func TestLegacyMapPointPreservesHouseID(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	old, ok := index.Find("Лахтинский проспект2 к3")
	if !ok {
		t.Fatal("legacy fixture missing")
	}
	m, err := citymap.Load(t.TempDir(), index)
	if err != nil {
		t.Fatal(err)
	}
	d, ok := m.Detail("spb", "spb-legacy-"+old.ID())
	if !ok || d.Status != "known" || d.House == nil {
		t.Fatal(d, ok)
	}
}
