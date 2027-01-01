package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestUnifiedHTTPEqualForAllExplicitIntentOwnerUsage(t *testing.T) {
	dir := t.TempDir()
	geo := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Pavilion","address":"23 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`
	if e := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(geo), 0600); e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	var calls atomic.Int32
	m.SetUnifiedFreeClaims(func(city, id string) map[string][]citymap.Fact {
		return map[string][]citymap.Fact{"years": {{Value: "1920", Source: citymap.Source{URL: "https://www.wikidata.org/wiki/Q1"}, Confidence: "source_reported"}}}
	})
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		calls.Add(1)
		return citymap.ResearchResult{Facts: map[string]citymap.Fact{"style": {Value: "Modernism", Source: citymap.Source{URL: "https://museum.example/building"}}}, UnifiedDiagnostics: &citymap.UnifiedDiagnostics{CandidateResults: 1, Hosts: []citymap.UnifiedHostDiagnostic{{Host: "www.mos.ru", Results: 1, NotApproved: 1}}}}, nil
	}); e != nil {
		t.Fatal(e)
	}
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	defer func() { http.DefaultTransport = original }()
	visitors, e := auth.New([]auth.Provider{auth.Yandex("id", "secret")}, "https://api.example"+CallbackPath, "https://app.example/", 3, "owner")
	if e != nil {
		t.Fatal(e)
	}
	app := New(nil, nil, nil, nil, "", visitors, m)
	sign := func(person string) string {
		sum := sha256.Sum256([]byte("verifier"))
		start := request(app, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
		page, _ := url.Parse(start.Header().Get("Location"))
		back := request(app, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(page.Query().Get("state")), "")
		page, _ = url.Parse(back.Header().Get("Location"))
		b, _ := json.Marshal(map[string]string{"ticket": page.Query().Get("signin"), "verifier": "verifier"})
		res := request(app, "POST", "/v1/auth/session", string(b))
		var tok struct{ Session string }
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &tok) != nil || tok.Session == "" {
			t.Fatal(res.Code, res.Body)
		}
		return tok.Session
	}
	do := func(method, path, token, marker string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if marker != "" {
			req.Header.Set(paidIntentHeader, marker)
		}
		rr := httptest.NewRecorder()
		app.ServeHTTP(rr, req)
		return rr
	}
	path := "/v1/building-research/samui-osm-way-1?city=samui"
	rr := do("GET", path, "", "")
	var d citymap.UnifiedDetail
	if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &d) != nil || d.BuildingFacts["years"].Value != "1920" || d.Reason != "auth_required" || d.RequestedID != "samui-osm-way-1" || calls.Load() != 0 {
		t.Fatal(rr.Code, rr.Body)
	}
	if rr = do("POST", path, "", explicitPaidIntent); rr.Code != 401 || calls.Load() != 0 {
		t.Fatal(rr.Code, rr.Body)
	}
	one, two, owner := sign("visitor-one"), sign("visitor-two"), sign("owner")
	if rr = do("POST", path, one, ""); rr.Code != 428 || calls.Load() != 0 {
		t.Fatal(rr.Code, rr.Body)
	}
	if rr = do("POST", path+"&accuracy=strict", one, explicitPaidIntent); rr.Code != 202 {
		t.Fatal(rr.Code, rr.Body)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		rr = do("GET", path, two, "")
		d = citymap.UnifiedDetail{}
		if rr.Code == 200 && json.Unmarshal(rr.Body.Bytes(), &d) == nil && d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(rr.Code, rr.Body)
		}
		time.Sleep(time.Millisecond)
	}
	if d.BuildingFacts["style"].Value != "Modernism" || d.BuildingFacts["style"].Confidence != "ai_found" || d.SearchAvailable || d.Diagnostics != nil || calls.Load() != 1 {
		t.Fatal(d)
	}
	job := d.JobID
	ownerView := do("GET", path+"&accuracy=expanded", owner, "")
	var ownerDetail citymap.UnifiedDetail
	if ownerView.Code != 200 || json.Unmarshal(ownerView.Body.Bytes(), &ownerDetail) != nil || ownerDetail.Diagnostics == nil || len(ownerDetail.Diagnostics.Hosts) != 1 {
		t.Fatal(ownerView.Code, ownerView.Body)
	}
	tracePath := "/v1/admin/building-research/jobs/" + job
	if trace := do("GET", tracePath, two, ""); trace.Code != 403 {
		t.Fatal(trace.Code, trace.Body)
	}
	trace := do("GET", tracePath, owner, "")
	var tr citymap.UnifiedJobTrace
	if trace.Code != 200 || json.Unmarshal(trace.Body.Bytes(), &tr) != nil || tr.JobID != job || tr.Diagnostics == nil || len(tr.Diagnostics.Hosts) != 1 || tr.JobReservedMilliRub != 3000 || strings.Contains(trace.Body.String(), "user_hash") || strings.Contains(trace.Body.String(), "23 Shore Road") || calls.Load() != 1 {
		t.Fatal(trace.Code, trace.Body)
	}
	if trace := do("GET", "/v1/admin/building-research/jobs/invalid", owner, ""); trace.Code != 404 {
		t.Fatal(trace.Code, trace.Body)
	}
	rr = do("GET", path+"&accuracy=strict", two, "")
	var strict citymap.UnifiedDetail
	if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &strict) != nil || strict.Accuracy != "strict" || strict.JobID != job || strict.BuildingFacts["style"].Confidence != "unknown" || strict.BuildingFacts["years"].Confidence != "unknown" || len(strict.FilteredFields) != 2 || strict.FilteredFields[0] != "years" || strict.FilteredFields[1] != "style" || calls.Load() != 1 {
		t.Fatal(rr.Code, rr.Body)
	}
	rr = do("GET", path+"&accuracy=expanded", two, "")
	var wide citymap.UnifiedDetail
	if rr.Code != 200 || json.Unmarshal(rr.Body.Bytes(), &wide) != nil || wide.Accuracy != "expanded" || wide.JobID != job || wide.BuildingFacts["style"].Value != "Modernism" || wide.BuildingFacts["years"].Value != "1920" || calls.Load() != 1 {
		t.Fatal(rr.Code, rr.Body)
	}
	if rr = do("POST", path+"&accuracy=bogus", two, explicitPaidIntent); rr.Code != 400 || calls.Load() != 1 {
		t.Fatal(rr.Code, rr.Body)
	}
	if rr = do("GET", "/v1/admin/building-research/usage", two, ""); rr.Code != 403 {
		t.Fatal(rr.Code, rr.Body)
	}
	if rr = do("GET", "/v1/admin/building-research/usage", owner, ""); rr.Code != 200 {
		t.Fatal(rr.Code, rr.Body)
	}
	if rr = do("POST", path+"&accuracy=expanded", two, explicitPaidIntent); rr.Code != 200 || calls.Load() != 1 {
		t.Fatal(rr.Code, rr.Body)
	}
	if rr = do("GET", "/v1/building-research/samui-osm-way-1?city=spb", one, ""); rr.Code != 404 {
		t.Fatal(rr.Code, rr.Body)
	}
}
