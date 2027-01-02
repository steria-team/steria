package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOSMOptInReadOnlyRoute(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := citymap.Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	const id = "samui-osm-way-1144600396"
	url := "/v1/feature/" + id + "/osm?city=samui"
	query := func(mux *http.ServeMux, method, target string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(method, target, nil))
		return r
	}
	mux := http.NewServeMux()
	addOSMEnrichment(mux, m)
	if r := query(mux, "GET", url); r.Code != 404 {
		t.Fatalf("disabled: %d", r.Code)
	}
	if err := m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	mux = http.NewServeMux()
	addOSMEnrichment(mux, m)
	r := query(mux, "GET", url)
	var d citymap.OSMIdentity
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil || d.Provenance != "osm" || r.Header().Get("X-Data-Attribution") == "" {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	if r := query(mux, "POST", url); r.Code != 405 {
		t.Fatal(r.Code)
	}
	if r := query(mux, "GET", "/v1/feature/missing/osm?city=samui"); r.Code != 404 {
		t.Fatal(r.Code)
	}
	if r := query(mux, "GET", "/v1/feature/"+id+"/osm?city=spb"); r.Code != 400 {
		t.Fatal(r.Code)
	}
}

func TestCuratedSiteEvidenceReadOnlyHTTP(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := citymap.Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	addOSMEnrichment(mux, m)
	url := "/v1/feature/samui-osm-way-189845960/osm?city=samui"
	r := httptest.NewRecorder()
	mux.ServeHTTP(r, httptest.NewRequest("GET", url, nil))
	var d citymap.OSMIdentity
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil || d.Name != "Samui Beach Resort" ||
		d.SiteEvidence == nil || d.SiteEvidence.Name != "4U Resort Koh Samui" ||
		d.SiteEvidence.Relationship != "official_name_at_same_address" ||
		r.Header().Get("X-Data-Attribution") == "" || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %s", r.Code, r.Body)
	}
	r = httptest.NewRecorder()
	mux.ServeHTTP(r, httptest.NewRequest("POST", url, nil))
	if r.Code != 405 {
		t.Fatal(r.Code)
	}
}

func TestReviewedOperatorSiteGuestHTTP(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := citymap.Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	if err = m.EnableFullResearch(t.TempDir(), 20, 10, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		calls.Add(1)
		return citymap.ResearchResult{}, nil
	}); err != nil {
		t.Fatal(err)
	}
	m.EnableManagedRetrieval(true)
	mux := http.NewServeMux()
	addCityMap(mux, m, nil, nil, nil)
	get := func(method, target string) *httptest.ResponseRecorder {
		r := httptest.NewRecorder()
		mux.ServeHTTP(r, httptest.NewRequest(method, target, nil))
		return r
	}
	for _, tc := range []struct{ id, name, category, address string }{
		{"samui-osm-way-528060872", "Crystal Bay Beach Resort", "hotel", ""},
		{"samui-osm-way-532746570", "Phensiri (เพ็ญศิริ)", "restaurant", "80/30 Moo 3, Suan Uthit Road, Chaweng Beach, Bo Phut, Ko Samui 84320"},
	} {
		base := "/v1/feature/" + tc.id
		detail := base + "?city=samui&enrichment=1"
		before := get("GET", detail)
		if before.Code != 200 {
			t.Fatal(before.Code, before.Body)
		}
		r := get("GET", base+"/osm?city=samui")
		var d citymap.OSMIdentity
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil || d.SiteEvidence == nil || d.SiteEvidence.Name != tc.name || d.SiteEvidence.Relationship != "reviewed_operator_site" || d.SiteEvidence.Scope != "site" || d.SiteEvidence.Category != tc.category || d.SiteEvidence.Address != tc.address || d.SiteEvidence.CorroboratingSourceURL == "" || d.SiteEvidence.CorroboratingPublisher == "" || r.Header().Get("Cache-Control") != "no-store" || r.Header().Get("X-Data-Attribution") == "" {
			t.Fatal(r.Code, r.Body)
		}
		for _, field := range []string{`"source_lat"`, `"source_lon"`, `"distance_to_osm_m"`, `"years"`, `"architect"`, `"photo"`, `"mapped_name_status"`} {
			if strings.Contains(r.Body.String(), field) {
				t.Fatal("unexpected field", field, r.Body)
			}
		}
		after := get("GET", detail)
		if after.Code != 200 || !bytes.Equal(before.Body.Bytes(), after.Body.Bytes()) || strings.Contains(after.Body.String(), `"reviewed_operator_site"`) || (tc.address != "" && strings.Contains(after.Body.String(), tc.address)) {
			t.Fatal("building detail changed", before.Body, after.Body)
		}
		if tc.id == "samui-osm-way-528060872" {
			// The separately approved site_info.address is not the
			// earlier curated operator relationship and must coexist
			// without changing bytes on reading /osm.
			var card citymap.Detail
			if json.Unmarshal(after.Body.Bytes(), &card) != nil ||
				card.SiteInfo["address"].Value != "Crystal Bay Beach Resort · 205 Moo 4, Had Thongtakian, Lamai, Amphoe Ko Samui, 84310" ||
				card.SiteInfo["address"].Evidence != "reviewed_operator_site_address" ||
				card.SiteInfo["address"].Source.URL != "https://crystalbaysamui.com/beachresort/about.php" ||
				card.SiteInfo["address"].IsVerified() || card.Address != "" ||
				card.BuildingFacts["address"].Value != "" || card.BuildingFacts["years"].Value != "" {
				t.Fatal("incorrect separately reviewed site projection", after.Body)
			}
		}
		if r := get("POST", base+"/osm?city=samui"); r.Code != 405 {
			t.Fatal(r.Code)
		}
		for _, path := range []string{"research", "photo", "purpose"} {
			if r := get("POST", base+"/"+path+"?city=samui"); r.Code != 401 {
				t.Fatal(path, r.Code, r.Body)
			}
		}
	}
	if calls.Load() != 0 {
		t.Fatal("guest GET/POST started work")
	}
}
