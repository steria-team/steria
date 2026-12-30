package httpapi

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"net/http"
	"net/http/httptest"
	"path/filepath"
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
