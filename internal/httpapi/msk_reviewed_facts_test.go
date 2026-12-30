package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

// Exercise the same HTTP entry points used by the app, on exact three
// frozen OSM footprints plus one synthetic nearby non-reviewed control.
// No provider configuration, network call, raw map refresh or night job.
func TestMskReviewedFactsHTTPProjection(t *testing.T) {
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "true")
	const id = "msk-osm-way-49494822"
	input := "../citymap/testdata/msk_reviewed_footprints.json"
	raw, err := os.ReadFile(input)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	records := []map[string]any{
		{"feature_id": id, "source_fid": 3043274, "match": "exact_address_geometry", "iou": .753631, "r_years_string": "1917", "year_precision": "approximate_or_sentinel"},
		{"feature_id": "msk-osm-relation-5371132", "source_fid": 3029046, "match": "exact_address_geometry", "iou": .85019, "r_years_string": "XVIII - XIX вв.", "year_precision": "approximate_or_sentinel"},
		{"feature_id": "msk-osm-way-52475408", "source_fid": 3017488, "match": "exact_address_geometry", "iou": .757254, "r_years_string": "XVII в.", "year_precision": "approximate_or_sentinel"},
	}
	history, err := json.Marshal(map[string]any{
		"version": 1, "city": "msk", "source": "how-old-is-this.house", "source_url": "https://kontikimaps.ru/how-old/cities250/datasets/",
		"license": "ODbL-1.0", "attribution": "© how-old-is-this.house, 2024", "dataset_snapshot": "2023-11-18",
		"footprints_sha256": hex.EncodeToString(sum[:]), "records": records,
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	side := filepath.Join(dir, "history.json")
	if err = os.WriteFile(side, history, 0600); err != nil {
		t.Fatal(err)
	}
	if err = citymap.BuildMetroPack(citymap.PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: "2026-12-29T00:11:00Z", HOITH: side}); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	app := New(nil, nil, nil, nil, "", nil, m)
	r := request(app, "GET", "/v1/feature/"+id+"?city=msk", "")
	var detail struct {
		BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
		House         houses.House                   `json:"house"`
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &detail) != nil {
		t.Fatal(r.Code, r.Body)
	}
	f := detail.BuildingFacts["years"]
	if f.Value != "1895–1897" || f.Confidence != "verified" || !f.Conflict || detail.House.Years == nil || *detail.House.Years != "1917" || !reflect.DeepEqual(detail.BuildingFacts, detail.House.BuildingFacts) {
		t.Fatal("HTTP detail lost canonical correction or raw baseline", detail)
	}
	hasOld := false
	for _, s := range f.Sources {
		hasOld = hasOld || s.Value == "1917" && s.Confidence == "source_reported"
	}
	if !hasOld {
		t.Fatal("HTTP lost contradictory baseline")
	}
	r = request(app, "GET", "/v1/city/houses?city=msk&limit=100", "")
	var list struct {
		Houses []houses.House `json:"houses"`
		Total  int            `json:"total"`
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &list) != nil || list.Total != 3 || len(list.Houses) != 3 {
		t.Fatal(r.Code, r.Body)
	}
	found := false
	for _, h := range list.Houses {
		if h.FeatureID == id {
			found = reflect.DeepEqual(h.BuildingFacts, detail.BuildingFacts)
		}
		if h.FeatureID == "msk-osm-way-52475408" && h.BuildingFacts["purpose"].Confidence != "unknown" {
			t.Fatal("invented current use", h)
		}
	}
	if !found {
		t.Fatal("HTTP list differs")
	}
	r = request(app, "GET", "/v1/house/nearby?city=msk&feature_id="+id, "")
	var near struct {
		House houses.House `json:"house"`
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &near) != nil || !reflect.DeepEqual(near.House.BuildingFacts, detail.BuildingFacts) {
		t.Fatal("HTTP nearby differs", r.Code, r.Body)
	}
	r = request(app, "GET", "/v1/house?city=msk&address="+url.QueryEscape("Международная улица, 10 с2"), "")
	var lookup houses.House
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &lookup) != nil || !reflect.DeepEqual(lookup.BuildingFacts, detail.BuildingFacts) {
		t.Fatal("HTTP lookup differs", r.Code, r.Body)
	}
}

func TestMskReviewedFactsActualPack(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual immutable packs not supplied")
	}
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "true")
	m, err := citymap.Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	app := New(nil, nil, nil, nil, "", nil, m)
	for _, tc := range []struct {
		id, actual, legacy, purpose, precision string
		conflict                               bool
	}{
		{"msk-osm-way-49494822", "1895–1897", "1917", "Православный храм", "construction_year_range", true},
		{"msk-osm-relation-5371132", "XVIII - XIX вв.", "XVIII - XIX вв.", "Мемориальный музей и научная библиотека", "multi_period_centuries", false},
		{"msk-osm-way-52475408", "XVII в.", "XVII в.", "", "second_half_century", false},
	} {
		r := request(app, "GET", "/v1/feature/"+tc.id+"?city=msk", "")
		var d struct {
			BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
			House         houses.House                   `json:"house"`
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil {
			t.Fatal(r.Code, r.Body)
		}
		f := d.BuildingFacts["years"]
		if f.Value != tc.actual || f.Confidence != "verified" || f.Conflict != tc.conflict || len(f.Sources) < 2 || f.Sources[0].Precision != tc.precision || d.House.Years == nil || *d.House.Years != tc.legacy || d.BuildingFacts["purpose"].Value != tc.purpose || d.BuildingFacts["name"].Conflict || d.BuildingFacts["address"].Conflict {
			t.Fatal(tc.id, f, d)
		}
		if !reflect.DeepEqual(d.BuildingFacts, d.House.BuildingFacts) {
			t.Fatal("detail mismatch", tc.id)
		}
		t.Logf("%s canonical %s / legacy %s / confidence %s / conflict %t", tc.id, f.Value, *d.House.Years, f.Confidence, f.Conflict)
	}
}
