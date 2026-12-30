package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

func TestSamuiReviewedPagodaGuestHTTPApproximateReadOnly(t *testing.T) {
	t.Setenv("MAP_CANONICAL_FACTS_ENABLED", "true")
	dir := filepath.Join("..", "..", "map-data")
	m, err := citymap.Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	// Real service and real approximate planner, deliberately no Studio.
	// Any attempt to render would fail. Only read/unauthenticated operations.
	pics, err := pictures.NewService(t.TempDir(), pictures.Cities["samui"], nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	pics.SetApproximateEnabled(true)
	app := New(nil, pics, nil, nil, "", nil, m)
	get := func(method, path string) *httptest.ResponseRecorder {
		rr := httptest.NewRecorder()
		app.ServeHTTP(rr, httptest.NewRequest(method, path, nil))
		return rr
	}
	const path = "/v1/feature/samui-osm-way-179791388"
	r := get(http.MethodGet, path+"?city=samui&enrichment=1")
	var d citymap.Detail
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil || d.BuildingFacts["purpose"].Confidence != "verified" || d.BuildingFacts["purpose"].Value != "Буддийская пагода-реликварий" || d.BuildingFacts["style"].Confidence != "source_reported" || d.BuildingFacts["years"].Confidence != "unknown" || d.BuildingFacts["architect"].Confidence != "unknown" || len(d.SiteInfo) != 0 || d.SiteSourceID != "" || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(r.Code, r.Body)
	}
	raw, err := json.Marshal(d.House)
	if err != nil {
		t.Fatal(err)
	}
	var h houses.House
	if json.Unmarshal(raw, &h) != nil || h.Photo != nil || h.IllustrationApproximateAvailable == nil || !*h.IllustrationApproximateAvailable || !strings.Contains(h.IllustrationApproximate, "/approximate?") || !strings.Contains(h.IllustrationApproximate, "feature_id=samui-osm-way-179791388") || h.BuildingFacts["purpose"].Value != d.BuildingFacts["purpose"].Value {
		t.Fatal("expected real approximate capability, not photo or generation", string(raw))
	}
	if r := get(http.MethodGet, h.IllustrationApproximate); r.Code != 204 {
		t.Fatal(r.Code, r.Body)
	}
	if r := get(http.MethodPost, h.IllustrationApproximate); r.Code != 401 {
		t.Fatal(r.Code, r.Body)
	}
	if r := get(http.MethodGet, path+"/osm?city=samui"); r.Code != 200 || strings.Contains(r.Body.String(), "reviewed_operator_site") || strings.Contains(r.Body.String(), `"decision":"accepted"`) {
		t.Fatal("building facts became site anchor", r.Code, r.Body)
	}
	neighbor := get(http.MethodGet, "/v1/feature/samui-osm-way-169779893?city=samui")
	var n citymap.Detail
	if neighbor.Code != 200 || json.Unmarshal(neighbor.Body.Bytes(), &n) != nil || n.BuildingFacts["purpose"].Confidence != "unknown" || n.BuildingFacts["style"].Confidence != "unknown" {
		t.Fatal("nearby contour changed", neighbor.Code, neighbor.Body)
	}
}
