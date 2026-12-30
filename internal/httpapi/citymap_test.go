package httpapi

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"net/url"
	"os"
	"path/filepath"
	"strings"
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

func TestSamuiTextSearch(t *testing.T) {
	dir := t.TempDir()
	const snapshot = `{"type":"FeatureCollection","features":[
 {"type":"Feature","id":"samui-osm-way-11","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Example Hotel","source":"OpenStreetMap"}},
 {"type":"Feature","id":"samui-osm-way-12","geometry":{"type":"Point","coordinates":[100.01,9.5]},"properties":{"name":"Duplicate Hotel","address":"12 Beach Road","source":"OpenStreetMap"}},
 {"type":"Feature","id":"samui-osm-way-13","geometry":{"type":"Point","coordinates":[100.02,9.5]},"properties":{"name":"Duplicate Hotel","address":"13 Beach Road","source":"OpenStreetMap"}},
 {"type":"Feature","id":"samui-osm-way-14","geometry":{"type":"Point","coordinates":[100.03,9.5]},"properties":{"address":"15 Beach Road","source":"OpenStreetMap"}},
 {"type":"Feature","id":"samui-osm-way-15","geometry":{"type":"Point","coordinates":[100.04,9.5]},"properties":{"source":"OpenStreetMap"}}
 ]}`
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	h := New(nil, nil, nil, nil, "", nil, m)
	var s struct {
		Suggestions []citymap.SearchSuggestion `json:"suggestions"`
	}
	r := request(h, "GET", "/v1/suggest?city=samui&q=HOTEL", "")
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &s) != nil || len(s.Suggestions) != 3 {
		t.Fatal(r.Code, r.Body)
	}
	if s.Suggestions[0].Query != "Duplicate Hotel — 12 Beach Road" || s.Suggestions[1].FeatureID != "samui-osm-way-13" || s.Suggestions[2].Query != "Example Hotel" {
		t.Fatal(s)
	}
	for _, suggestion := range s.Suggestions {
		r = request(h, "GET", "/v1/house?city=samui&address="+url.QueryEscape(suggestion.Query), "")
		var house struct {
			FeatureID string `json:"feature_id"`
			CityID    string `json:"city_id"`
			Address   string `json:"r_adress"`
			Name      string `json:"r_name"`
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &house) != nil || house.FeatureID != suggestion.FeatureID || house.CityID != "samui" || house.Address != suggestion.Address || house.Name != suggestion.Name {
			t.Fatal(r.Code, r.Body)
		}
	}
	for _, key := range []string{"Duplicate Hotel", "unknown", "Example", ""} {
		if r = request(h, "GET", "/v1/house?city=samui&address="+url.QueryEscape(key), ""); r.Code != 404 {
			t.Fatal(key, r.Code, r.Body)
		}
	}
	if r = request(h, "GET", "/v1/house?city=samui&address="+url.QueryEscape(" exAMPLE   hotel "), ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"r_adress":""`) {
		t.Fatal(r.Code, r.Body)
	}
	if r = request(h, "GET", "/v1/house?city=samui&address=15+Beach+Road", ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"r_name":""`) {
		t.Fatal(r.Code, r.Body)
	}
}
