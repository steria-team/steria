package httpapi

import (
	"encoding/json"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestNYCActualFixtureRoutes(t *testing.T) {
	dir := t.TempDir()
	if err := citymap.BuildMetroPack(citymap.PackBuildOptions{City: "nyc", Input: "../citymap/testdata/nyc/buildings.geojson", OutputDir: dir, Snapshot: "2026-12-31T03:32:00Z"}); err != nil {
		t.Fatal(err)
	}
	if err := citymap.BuildArchitectIndex(dir, "nyc", filepath.Join(dir, "nyc-architects.json")); err != nil {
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
	for _, q := range []string{"350 5th Ave", "350 Fifth Avenue, Manhattan", "Empire State Building"} {
		r := request(app, "GET", "/v1/house?city=nyc&address="+url.QueryEscape(q), "")
		if r.Code != 200 {
			t.Fatal(q, r.Code, r.Body)
		}
		if header := r.Header().Get("X-Data-Attribution"); !strings.Contains(header, "NYC Open Data") || strings.Contains(header, "OpenStreetMap") {
			t.Fatal("wrong attribution", header)
		}
		var h houses.House
		if err := json.Unmarshal(r.Body.Bytes(), &h); err != nil {
			t.Fatal(err)
		}
		if h.FeatureID != "nyc-oti-778052" || h.BuildingFacts["years"].Value != "1929 - 1931" || h.BuildingFacts["purpose"].Value != "" || h.BuildingFacts["original_purpose"].Value != "Commercial, offices" || h.Illustration != "" || h.IllustrationApproximate != "" || h.PurposeURL != "" {
			t.Fatal("incorrect building API", r.Body)
		}
	}
	for _, tc := range []struct {
		path string
		code int
		body string
	}{
		{"/v1/cities", 200, `"id":"nyc"`},
		{"/v1/map/features?city=nyc&bbox=-73.99,40.745,-73.98,40.751&zoom=17", 200, "nyc-oti-778052"},
		{"/v1/feature/nyc-oti-830792?city=nyc", 200, "1889 - 1890"},
		{"/v1/feature/nyc-oti-504294?city=nyc", 200, "metadata_only"},
		{"/v1/feature/nyc-oti-778052?city=spb", 404, ""},
		{"/v1/city/houses?city=nyc&limit=2", 200, `"total":3`},
		{"/v1/suggest?city=nyc&q=350+Fifth", 200, "nyc-oti-778052"},
		{"/v1/house/nearby?city=nyc&feature_id=nyc-oti-778052", 200, "nyc-oti-778052"},
		{"/v1/architect?city=nyc&name=" + url.QueryEscape("Shreve, Lamb & Harmon [William Lamb]"), 200, "unresolved_source_label"},
	} {
		r := request(app, "GET", tc.path, "")
		if r.Code != tc.code || !strings.Contains(r.Body.String(), tc.body) {
			t.Fatal(tc.path, r.Code, r.Body)
		}
	}
	for _, path := range []string{"/v1/feature/nyc-oti-778052/photo?city=nyc", "/v1/feature/nyc-oti-778052/purpose?city=nyc", "/v1/feature/nyc-oti-778052/research?city=nyc"} {
		if r := request(app, "POST", path, ""); r.Code != 401 {
			t.Fatal(path, r.Code, r.Body)
		}
	}
}
