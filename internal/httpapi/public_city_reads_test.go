package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestPublicCityRawBoundaryAndProjection(t *testing.T) {
	if _, ok := projectPublicMap(citymap.FeatureCollection{}); ok {
		t.Fatal("nil map feature payload")
	}
	// The previous Encoder.Encode appends exactly one newline to JSON.
	// Two quote bytes + 1 newline means Max-3 raw characters fits exactly.
	max := strings.Repeat("x", publicResponseMax-3)
	if status := publicCitySourceStatus(max); status != 200 {
		t.Fatal("exact boundary rejected", status)
	}
	if status := publicCitySourceStatus(max + "x"); status != 413 {
		t.Fatal("one byte over limit accepted", status)
	}
	if status := publicCitySourceStatus(math.NaN()); status != 500 {
		t.Fatal("invalid source JSON", status)
	}
	called := false
	projection := func() (any, bool) { called = true; return map[string]any{"features": []any{}}, true }
	r := httptest.NewRequest("GET", "/v1/map/features?city=msk", nil)
	for _, source := range []any{max + "x", math.NaN()} {
		w := httptest.NewRecorder()
		called = false
		writePublicCityResult(w, r, source, projection)
		if called || w.Code != 503 || strings.Contains(w.Body.String(), max[:100]) || w.Body.Len() > 500 || w.Header().Get("X-Data-Attribution") != "" {
			t.Fatal("guard ran projection/exposed raw body", w.Code, w.Body.Len(), called)
		}
	}
	for _, geometry := range []citymap.Geometry{{Type: "Point", Coordinates: json.RawMessage("[")}, {Type: "Point", Coordinates: json.RawMessage("[1]")}} {
		src := citymap.FeatureCollection{Type: "FeatureCollection", Features: []citymap.Feature{{ID: "msk-osm-way-1", Type: "Feature", Geometry: geometry}}}
		w := httptest.NewRecorder()
		writePublicCityResult(w, r, src, func() (any, bool) { return projectPublicMap(src) })
		if w.Code != 503 || strings.Contains(w.Body.String(), "msk-osm-way-1") {
			t.Fatal("malformed geometry exposed", w.Code, w.Body)
		}
	}
	w := httptest.NewRecorder()
	called = false
	writePublicCityResult(w, r, []int{1}, projection)
	if !called || w.Code != 200 || w.Header().Get("X-Data-Attribution") == "" {
		t.Fatal("valid projection failed", w.Code, w.Body)
	}
}

func TestPublicCityFeedTypedWireParitySynthetic(t *testing.T) {
	no := false
	private := houses.ResearchFact{Value: "Hidden internal use", Source: houses.ResearchSource{URL: "https://internal.local/private"}, Verified: &no, Confidence: "ai_found"}
	h := houses.House{CityID: "msk", FeatureID: "msk-osm-way-123", Address: "Fixture Street 1", Name: "Fixture Building", BuildingFacts: map[string]houses.BuildingFact{},
		ResearchInfo: map[string]houses.ResearchFact{"purpose": private}}
	raw := fixturePublicJPEG(t)
	rec := fixtureMediaRecord(t, raw, "photo")
	dir := t.TempDir()
	writeFixture(t, dir, rec.localName(), string(raw))
	writePublicManifest(t, dir, []publicMediaRecord{rec})
	media, e := loadPublicMedia(dir)
	if e != nil {
		t.Fatal(e)
	}
	defer media.root.Close()
	h.Photo = &houses.Photo{URL: houses.PhotoPath + rec.ID, Page: rec.SourcePage, Author: rec.Author, License: rec.License, LicenseURL: rec.LicenseURL, Source: "private link", ID: "private opaque"}
	featured := []houses.House{h, {CityID: "msk", FeatureID: "msk-osm-way-456", Name: "Unapproved feature", Address: "Fixture Street 2"}}
	var nilRows []houses.House
	empty := []houses.House{}
	for _, src := range []cityFeedResult{
		{FeaturedHouses: &featured, Houses: featured, Total: 2},
		{FeaturedHouses: &nilRows, Houses: empty},
		{FeaturedHouses: &empty, Houses: empty},
		{Houses: empty}, {Houses: nil},
	} {
		b, e := json.Marshal(src)
		if e != nil {
			t.Fatal(e)
		}
		old, okOld := projectPublicRead(publicReadRoute{kind: publicFeed}, b, media)
		now, okNow := projectPublicFeed(src, media)
		if okOld != okNow || mustPublicJSON(t, old) != mustPublicJSON(t, now) {
			t.Fatal("typed/wire mismatch", string(b), old, now)
		}
		if strings.Contains(mustPublicJSON(t, now), "Hidden internal use") || strings.Contains(mustPublicJSON(t, now), "private opaque") {
			t.Fatal("private source leaked", now)
		}
	}
	src := cityFeedResult{FeaturedHouses: &featured, Houses: featured, Total: 2}
	a, ok := projectPublicFeed(src, media)
	if !ok || !strings.Contains(mustPublicJSON(t, a), rec.SourcePage) {
		t.Fatal("synthetic approved credit lost", a)
	}
	var out struct {
		Featured []publicHouseDTO `json:"featured_houses"`
		Houses   []publicHouseDTO `json:"houses"`
	}
	if json.Unmarshal([]byte(mustPublicJSON(t, a)), &out) != nil || len(out.Featured) != 1 || len(out.Houses) != 2 || out.Houses[1].Photo != nil {
		t.Fatal("media projection mismatch", out)
	}
}

// The owner metro catalog historically appends ResearchSources while
// ranging over a Go map. Only that explicitly unordered array may vary.
// Preserve every other array (house order, claims, geometry) as-is.
func normalizedOwnerResearchSources(body []byte) []byte {
	var value any
	if json.Unmarshal(body, &value) != nil {
		return nil
	}
	var visit func(any)
	visit = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			for k, child := range x {
				if k == "research_sources" {
					if list, ok := child.([]any); ok {
						sort.Slice(list, func(i, j int) bool {
							a, _ := json.Marshal(list[i])
							b, _ := json.Marshal(list[j])
							return bytes.Compare(a, b) < 0
						})
					}
				}
				visit(child)
			}
		case []any:
			for _, child := range x {
				visit(child)
			}
		}
	}
	visit(value)
	b, _ := json.Marshal(value)
	return b
}

func comparePublicCityHTTP(t *testing.T, m *citymap.Map, idx *houses.Index, paths []string) {
	t.Helper()
	s := localVisitors(t)
	owner, visitor := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	// This raw handler is the same ordinary city route used by B; wrapping it
	// with nil typed reads reproduces the B capture/decode path.
	oldLocal := newAPI(idx, nil, nil, nil, "", s, false, m)
	oldGuest := publicReadOnlyHandlerWithCityReads(oldLocal, ownerOnlyHandler(oldLocal, s), s, nil, idx, nil)
	direct := newAPIMode(idx, nil, nil, nil, "", s, true, true, nil, m)
	for _, p := range paths {
		for roleIndex, role := range []struct {
			token  string
			method string
		}{{"", "GET"}, {visitor, "GET"}, {owner, "GET"}, {"", "HEAD"}, {visitor, "HEAD"}, {owner, "HEAD"}, {"invalid", "GET"}, {"", "POST"}, {"", "OPTIONS"}} {
			invoke := func(app http.Handler) *httptest.ResponseRecorder {
				r := httptest.NewRequest(role.method, p, nil)
				if role.token != "" {
					r.Header.Set("Authorization", "Bearer "+role.token)
				}
				w := httptest.NewRecorder()
				app.ServeHTTP(w, r)
				return w
			}
			before, after := invoke(oldGuest), invoke(direct)
			equal := bytes.Equal(before.Body.Bytes(), after.Body.Bytes())
			if !equal && role.token == owner && before.Code == 200 && strings.HasPrefix(p, "/v1/city/houses?") {
				a, b := normalizedOwnerResearchSources(before.Body.Bytes()), normalizedOwnerResearchSources(after.Body.Bytes())
				if a != nil && bytes.Equal(a, b) {
					equal = true
					t.Logf("owner %s identical except pre-existing unordered research_sources", p)
				}
			}
			if before.Code != after.Code || !equal {
				a, b := before.Body.Bytes(), after.Body.Bytes()
				i := 0
				for i < min(len(a), len(b)) && a[i] == b[i] {
					i++
				}
				t.Fatalf("%s %s role=%d: captured %d size=%d != typed %d size=%d at byte %d; before=%.300s after=%.300s", role.method, p, roleIndex, before.Code, len(a), after.Code, len(b), i, a[max(0, i-70):min(len(a), i+230)], b[max(0, i-70):min(len(b), i+230)])
			}
			for _, key := range []string{"Cache-Control", "Vary", "X-Data-Attribution", "Access-Control-Expose-Headers", "Content-Type", "X-Steria-Owner-Gate"} {
				if before.Header().Get(key) != after.Header().Get(key) {
					t.Fatal("header mismatch", p, role.method, key, before.Header(), after.Header())
				}
			}
		}
	}
}

func TestPublicCityTypedCapturedParity(t *testing.T) {
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	dir := metroPacks(t)
	m, e := citymap.Load("", idx)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	paths := []string{
		"/v1/map/features?city=msk&bbox=37.60,55.74,37.64,55.78&zoom=17",
		"/v1/map/features?city=bangkok&bbox=100.50,13.72,100.53,13.74&zoom=17",
		"/v1/map/features?city=bangkok&bbox=100.50,13.72,100.53,13.74&zoom=14",
		"/v1/map/features?city=msk&bbox=37.60,55.74,37.64,55.78&zoom=0",
		"/v1/map/features?city=msk&bbox=NaN,55.74,37.64,55.78&zoom=17",
		"/v1/map/features?city=msk&bbox=bad,55.74,37.64,55.78&zoom=17",
		"/v1/map/features?city=msk&bbox=37.60,55.74&zoom=17",
		"/v1/map/features?city=unsupported&bbox=37,55,38,56&zoom=17",
		"/v1/map/features?city=nyc&bbox=-74,40,-73,41&zoom=17",
		"/v1/map/features?city=msk&bbox=37,55,38,56&zoom=17&city=spb",
		"/v1/map/features?city=msk&bbox=37,55,38,56&zoom=17&token=hidden",
		"/v1/city/houses?city=msk&limit=100",
		"/v1/city/houses?city=msk&offset=999&limit=20",
		"/v1/city/houses?city=msk&offset=-1",
		"/v1/city/houses?city=msk&limit=0",
		"/v1/city/houses?city=unsupported",
		"/v1/city/houses?city=nyc",
		"/v1/city/houses?city=bangkok&offset=0&limit=10",
		"/v1/city/houses?city=spb&offset=0&limit=6",
		"/v1/city/houses?city=spb&offset=6&limit=6",
		"/v1/city/houses?city=msk&offset=0&offset=1",
		"/v1/city/houses?city=msk&limit=100&session_token=secret",
	}
	comparePublicCityHTTP(t, m, idx, paths)
}

func TestPublicCityActualFrozenPacksParity(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual packs not supplied; paired HTTP harness separately verifies frozen dataset")
	}
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load(dir, idx)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableCuratedLandmarkPhotos(dir); e != nil {
		t.Fatal("curated immutable metadata", e)
	}
	// The fixed public data viewports cover all five cities; dense Moscow must
	// not collapse into an empty fast path. Other known/empty routes are fixed.
	paths := []string{
		"/v1/map/features?city=msk&bbox=37.60,55.74,37.64,55.78&zoom=17",
		"/v1/map/features?city=spb&bbox=30.30,59.93,30.34,59.95&zoom=17",
		"/v1/map/features?city=samui&bbox=100.04,9.48,100.08,9.52&zoom=17",
		"/v1/map/features?city=bangkok&bbox=100.50,13.72,100.53,13.74&zoom=17",
		"/v1/map/features?city=nyc&bbox=-73.99,40.73,-73.97,40.76&zoom=17",
	}
	for _, city := range []string{"msk", "samui", "bangkok", "nyc", "spb"} {
		paths = append(paths, fmt.Sprintf("/v1/city/houses?city=%s&limit=6", city), fmt.Sprintf("/v1/city/houses?city=%s&offset=6&limit=6", city))
	}
	comparePublicCityHTTP(t, m, idx, paths)
	dense := m.Features("msk", citymap.Bounds{37.60, 55.74, 37.64, 55.78}, 17)
	if len(dense.Features) != 500 || !dense.Truncated {
		t.Fatal("actual dense map not covered", len(dense.Features), dense.Truncated)
	}
}
