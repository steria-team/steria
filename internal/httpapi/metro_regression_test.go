package httpapi

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

func readAPIResponse[T any](t *testing.T, r *httptest.ResponseRecorder, status int) T {
	t.Helper()
	if r.Code != status || !strings.HasPrefix(r.Header().Get("Content-Type"), "application/json") {
		t.Fatalf("expected JSON and status %d, got %d: %s", status, r.Code, r.Body)
	}
	var v T
	if err := json.Unmarshal(r.Body.Bytes(), &v); err != nil {
		t.Fatalf("invalid JSON response: %v", err)
	}
	return v
}

func checkAPIError(t *testing.T, r *httptest.ResponseRecorder, status int, message string) {
	t.Helper()
	checkJSON(t, r, status, fmt.Sprintf(`{"message":{"Error":%q}}`, message))
}

func writeFixture(t *testing.T, dir, name, data string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The cities deliberately share a street address and a way number. Only the
// Bangkok footprints have public POIs, which belong to the sites inside them.
func metroPacks(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	const moscow = `{"type":"FeatureCollection","features":[
		{"type":"Feature","id":"msk-osm-way-1","geometry":{"type":"Point","coordinates":[37.61,55.75]},"properties":{"address":"1 Market Street","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`
	const bangkok = `{"type":"FeatureCollection","features":[
		{"type":"Feature","id":"bangkok-osm-way-1","geometry":{"type":"Polygon","coordinates":[[[100.51,13.73],[100.511,13.73],[100.511,13.731],[100.51,13.731],[100.51,13.73]]]},"properties":{"address":"1 Market Street","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}},
		{"type":"Feature","id":"bangkok-osm-way-2","geometry":{"type":"Polygon","coordinates":[[[100.52,13.73],[100.521,13.73],[100.521,13.731],[100.52,13.731],[100.52,13.73]]]},"properties":{"address":"2 Market Street","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/2"}}]}`
	const snapshot = "2026-12-26T00:00:00Z"
	osm := fmt.Sprintf(`{"version":1,"city":"bangkok","mask_id":"osm:bangkok:historic-river-core","license":"ODbL-1.0","snapshot":%q,"buildings_sha256":"%x","building_count":2,"pois":[
		{"source_id":"node/101","source_version":1,"lat":13.7305,"lon":100.5105,"name":"River Cafe East","kind":"amenity:cafe"},
		{"source_id":"node/102","source_version":1,"lat":13.7305,"lon":100.5205,"name":"River Cafe West","kind":"amenity:cafe"}]}`, snapshot, sha256.Sum256([]byte(bangkok)))
	for _, o := range []citymap.PackBuildOptions{
		{City: "msk", Input: writeFixture(t, dir, "msk.geojson", moscow), OutputDir: dir, Snapshot: snapshot},
		{City: "bangkok", Input: writeFixture(t, dir, "bangkok.geojson", bangkok), OutputDir: dir, Snapshot: snapshot, OSM: writeFixture(t, dir, "places.json", osm)},
	} {
		if err := citymap.BuildMetroPack(o); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestMetroPackFailureAndRecoveryOverHTTP(t *testing.T) {
	dir := metroPacks(t)
	index := filepath.Join(dir, "bangkok.pack", "entries.bin")
	good, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	bad := append([]byte(nil), good...)
	bad[0] ^= 1 // Preserve length so startup must detect the changed contents.
	if err := os.WriteFile(index, bad, 0600); err != nil {
		t.Fatal(err)
	}

	visitors := localVisitors(t)
	owner := visitorSession(t, visitors, "owner")
	open := func(t *testing.T) (http.Handler, error) {
		t.Helper()
		m, err := citymap.Load("", nil)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(m.Close)
		err = m.EnableMetropolises(dir)
		return New(nil, &fakeIllustrator{}, nil, &fakePurposes{}, "", visitors, m), err
	}
	card := func(t *testing.T, app http.Handler, city string) houses.House {
		t.Helper()
		r := request(app, "GET", "/v1/house?city="+city+"&address=1+Market+Street", "")
		h := readAPIResponse[houses.House](t, r, 200)
		if h.FeatureID != city+"-osm-way-1" || h.CityID != city || h.Address != "1 Market Street" || h.Illustration != illustrationPath+h.ID()+"?v="+pictures.Edition+"&city="+city+"&feature_id="+h.FeatureID || h.PurposeURL != "" {
			t.Fatalf("unexpected %s card: %+v", city, h)
		}
		return h
	}
	t.Run("one damaged city", func(t *testing.T) {
		app, err := open(t)
		if err == nil || !strings.Contains(err.Error(), "bangkok") {
			t.Fatalf("startup diagnostic: %v", err)
		}
		card(t, app, "msk")
		for _, path := range []string{"/v1/map/features?bbox=100.50,13.72,100.52,13.74&zoom=17", "/v1/city/houses?limit=1", "/v1/feature/bangkok-osm-way-1?enrichment=1", "/v1/house?address=1+Market+Street", "/v1/suggest?q=Market", "/v1/house/nearby?feature_id=bangkok-osm-way-1"} {
			checkAPIError(t, request(app, "GET", path+"&city=bangkok", ""), 404, "city unavailable")
		}
		checkJSON(t, request(app, "GET", "/v1/osm/search?city=bangkok&q=River", ""), 200, `{"enabled":false,"results":[]}`)
	})
	if err := os.WriteFile(index, good, 0600); err != nil {
		t.Fatal(err)
	}
	app, err := open(t)
	if err != nil {
		t.Fatal(err)
	}
	card(t, app, "msk")
	h := card(t, app, "bangkok")
	if h.Name != "" || h.Purpose != nil || h.SiteInfo["name"].Value != "River Cafe East" {
		t.Fatalf("POI and building information after restart: %+v", h)
	}
	checkAPIError(t, request(app, "GET", "/v1/feature/msk-osm-way-1?city=bangkok", ""), 404, "feature not found")
	checkAPIError(t, request(app, "GET", "/v1/house?city=bangkok", ""), 400, "address required")
	checkAPIError(t, request(app, "GET", "/v1/house/nearby?city=bangkok&address=1+Market+Street", ""), 400, "feature_id or lat and lon required")
	r := request(app, "GET", "/v1/house/nearby?city=bangkok&feature_id=bangkok-osm-way-1", "")
	near := readAPIResponse[citymap.NearbyResult](t, r, 200)
	if near.House.CityID != "bangkok" || near.House.FeatureID != h.FeatureID || near.Truncated || len(near.Nearby) != 1 ||
		near.Nearby[0].CityID != "bangkok" || near.Nearby[0].FeatureID != "bangkok-osm-way-2" {
		t.Fatalf("nearby buildings after restoring the Bangkok pack: %s", r.Body)
	}

	for _, tc := range []struct {
		city, query string
		status      int
		reason      string
	}{
		{"msk", "", 400, "moscow_managed_only"},
		{"msk", "&algorithm=managed&accuracy=strict", 503, "city_research_not_enabled"},
		{"bangkok", "", 503, "city_research_not_enabled"},
	} {
		id := tc.city + "-osm-way-1"
		path := "/v1/feature/" + id + "/research?city=" + tc.city + tc.query
		d := readAPIResponse[citymap.Detail](t, sessionRequest(app, "POST", path, owner), tc.status)
		if d.City != tc.city || d.ID != id || d.Reason != tc.reason || d.Quota == nil || !d.Quota.Unlimited {
			t.Fatalf("research policy for %s: %+v", path, d)
		}
	}
	// The cafe names are advertised only by the POI endpoint. They do not
	// turn either footprint into a researched building on the home page.
	checkJSON(t, request(app, "GET", "/v1/city/houses?city=bangkok&offset=0&limit=100", ""), 200, `{"featured_houses":[],"houses":[],"total":0}`)
	t.Run("public place search", func(t *testing.T) {
		search := func(q, limit string) []citymap.OSMSearchResult {
			t.Helper()
			r := request(app, "GET", "/v1/osm/search?city=bangkok&q="+url.QueryEscape(q)+"&limit="+limit, "")
			page := readAPIResponse[struct {
				Enabled bool
				Results []citymap.OSMSearchResult
			}](t, r, 200)
			if !page.Enabled || page.Results == nil || r.Header().Get("Cache-Control") != "no-store" || !strings.Contains(r.Header().Get("X-Data-Attribution"), "OpenStreetMap") {
				t.Fatalf("search %q: %v %s", q, r.Header(), r.Body)
			}
			return page.Results
		}
		all := search(" River Cafe ", "100")
		one := search("River Cafe", "1")
		if len(all) != 2 || len(one) != 1 || one[0].FeatureID != all[0].FeatureID || all[0].FeatureID == all[1].FeatureID {
			t.Fatalf("OSM search limit: all %+v, first %+v", all, one)
		}
		wantSites := map[string]string{"bangkok-osm-way-1": "node/101", "bangkok-osm-way-2": "node/102"}
		for _, result := range all {
			r := request(app, "GET", "/v1/feature/"+result.FeatureID+"/osm?city=bangkok", "")
			id := readAPIResponse[citymap.OSMIdentity](t, r, 200)
			if wantSites[result.FeatureID] == "" || id.SourceID != wantSites[result.FeatureID] || id.SourceID != result.Identity.SourceID || id.Scope != "site" || id.Decision != "accepted" {
				t.Fatalf("OSM search/detail mismatch: %+v %+v", result, id)
			}
		}
		q := strings.Repeat("ก", 120)
		if got := search(" "+q+" ", "100"); len(got) != 0 {
			t.Fatalf("unexpected Thai query matches: %+v", got)
		}
		checkAPIError(t, request(app, "GET", "/v1/osm/search?city=bangkok&q="+url.QueryEscape(q+"ก"), ""), 400, "invalid q")
		for _, limit := range []string{"", "0", "101", "1.5"} {
			checkAPIError(t, request(app, "GET", "/v1/osm/search?city=bangkok&q=River&limit="+limit, ""), 400, "invalid limit")
		}
		checkAPIError(t, request(app, "GET", "/v1/osm/search?city=msk&q=River", ""), 400, "unsupported city")
	})

	t.Run("viewport limits", func(t *testing.T) {
		for _, tc := range []struct {
			bbox, zoom string
			count      int
			truncated  bool
		}{
			{"100.509,13.729,100.512,13.732", "14", 0, false},
			{"100.509,13.729,100.512,13.732", "15", 1, false},
			{"100.509,13.729,100.512,13.732", "22", 1, false},
			{"-180,-90,180,90", "1", 0, false},
			{"-180,-90,180,90", "22", 0, true},
		} {
			r := request(app, "GET", "/v1/map/features?city=bangkok&bbox="+tc.bbox+"&zoom="+tc.zoom, "")
			page := readAPIResponse[citymap.FeatureCollection](t, r, 200)
			if page.Type != "FeatureCollection" || page.Features == nil || len(page.Features) != tc.count || page.Truncated != tc.truncated || tc.count == 1 && page.Features[0].ID != "bangkok-osm-way-1" {
				t.Errorf("bbox %s zoom %s: %s", tc.bbox, tc.zoom, r.Body)
			}
		}
	})
}
