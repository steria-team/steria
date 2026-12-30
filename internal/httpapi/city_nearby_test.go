package httpapi

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestCityNearby(t *testing.T) {
	dir := t.TempDir()
	for _, city := range []string{"samui", "msk", "bangkok"} {
		x, y := 100., 9.5
		if city == "msk" {
			x, y = 37.62, 55.75
		}
		if city == "bangkok" {
			x, y = 100.50, 13.746
		}
		features := []string{}
		for i, delta := range []float64{0, .001, .0002, .0001, .010, .0003, .0004, .0005} {
			// Deliberately not in distance order and one unnamed footprint.
			label := fmt.Sprintf("Building %d", i)
			if i == 3 {
				label = ""
			}
			lon := x + delta
			id := fmt.Sprintf("%s-osm-way-%d", city, i+1)
			features = append(features, fmt.Sprintf(`{"type":"Feature","id":%q,"geometry":{"type":"Polygon","coordinates":[[[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f]]]},"properties":{"name":%q,"source":"OpenStreetMap","source_url":%q}}`, id, lon, y, lon+.00004, y, lon+.00004, y+.00004, lon, y+.00004, lon, y, label, fmt.Sprintf("https://www.openstreetmap.org/way/%d", i+1)))
		}
		path := filepath.Join(dir, city+".geojson")
		if err := os.WriteFile(path, []byte(`{"type":"FeatureCollection","features":[`+strings.Join(features, ",")+"]}"), 0600); err != nil {
			t.Fatal(err)
		}
		if city != "samui" {
			if err := citymap.BuildMetroPack(citymap.PackBuildOptions{City: city, Input: path, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); err != nil {
				t.Fatal(err)
			}
		}
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, nil, nil, nil, "", nil, m)
	for _, city := range []string{"samui", "msk", "bangkok"} {
		t.Run(city, func(t *testing.T) {
			var got citymap.NearbyResult
			r := request(handler, "GET", "/v1/house/nearby?city="+city+"&feature_id="+city+"-osm-way-1", "")
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &got) != nil || len(got.Nearby) != 5 || got.Truncated {
				t.Fatal(r.Code, r.Body)
			}
			if got.House.FeatureID != city+"-osm-way-1" {
				t.Fatal(got.House)
			}
			for i, n := range got.Nearby {
				want := fmt.Sprintf("%s-osm-way-%d", city, []int{4, 3, 6, 7, 8}[i])
				if n.FeatureID != want || n.CityID != city || n.Lat == nil || n.Lon == nil || len(n.ResearchSources) == 0 || i > 0 && n.Distance < got.Nearby[i-1].Distance {
					t.Fatal(i, n, want)
				}
			}
			if got.Nearby[0].Name != "" {
				t.Fatal("invented name", got.Nearby[0])
			}
			r = request(handler, "GET", fmt.Sprintf("/v1/house/nearby?city=%s&lat=%.9f&lon=%.9f", city, *got.House.Lat, *got.House.Lon), "")
			var coordinate citymap.NearbyResult
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &coordinate) != nil || coordinate.House.FeatureID != "" || coordinate.Nearby[0].FeatureID != got.Nearby[0].FeatureID {
				t.Fatal(r.Code, r.Body)
			}
		})
	}
	for _, tc := range []struct {
		query string
		code  int
	}{
		{"city=foo&lat=9.5&lon=100", 400},
		{"city=samui", 400},
		{"city=samui&lat=9.5", 400},
		{"city=samui&lat=NaN&lon=100", 400},
		{"city=samui&lat=55.75&lon=37.62", 404},
		{"city=msk&feature_id=samui-osm-way-1", 404},
		{"city=bangkok&feature_id=bangkok-osm-way-99999", 404},
	} {
		r := request(handler, "GET", "/v1/house/nearby?"+tc.query, "")
		if r.Code != tc.code {
			t.Errorf("%s: %d want %d %s", tc.query, r.Code, tc.code, r.Body)
		}
	}
}

func TestActualCityNearby(t *testing.T) {
	packs := os.Getenv("NEARBY_ACTUAL_PACKS")
	if packs == "" {
		t.Skip("optional actual city pack smoke")
	}
	m, err := citymap.Load("../../map-data", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableMetropolises(packs); err != nil {
		t.Fatal(err)
	}
	handler := New(nil, nil, nil, nil, "", nil, m)
	for _, tc := range []struct {
		city     string
		lat, lon float64
	}{
		{"samui", 9.530, 100.058}, {"msk", 55.753, 37.620}, {"bangkok", 13.751, 100.493},
	} {
		var result struct {
			House     houses.House
			Nearby    []houses.Neighbor
			Truncated bool
		}
		r := request(handler, "GET", fmt.Sprintf("/v1/house/nearby?city=%s&lat=%f&lon=%f", tc.city, tc.lat, tc.lon), "")
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || len(result.Nearby) != 5 || result.Truncated {
			t.Fatal(tc.city, r.Code, r.Body)
		}
		id := result.Nearby[0].FeatureID
		r = request(handler, "GET", "/v1/house/nearby?city="+tc.city+"&feature_id="+id, "")
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || len(result.Nearby) != 5 || result.House.FeatureID != id {
			t.Fatal(tc.city, r.Code, r.Body)
		}
		for _, n := range result.Nearby {
			if n.FeatureID == id || n.CityID != tc.city {
				t.Fatal(n)
			}
		}
		t.Logf("%s %s nearest %s %dm", tc.city, id, result.Nearby[0].FeatureID, result.Nearby[0].Distance)
	}
}
