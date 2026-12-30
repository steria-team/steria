package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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

func TestInvalidCityMapParameters(t *testing.T) {
	m, err := citymap.Load(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	app := New(nil, nil, nil, nil, "", nil, m)
	for _, tc := range []struct{ path, message string }{
		{"/v1/city/houses?city=spb", "unsupported city"},
		{"/v1/city/houses?city=samui&offset=-1", "invalid offset"},
		{"/v1/city/houses?city=samui&offset=no", "invalid offset"},
		{"/v1/city/houses?city=samui&limit=101", "invalid limit"},
		{"/v1/map/features?city=unknown", "unsupported city"},
		{"/v1/map/features?city=samui&bbox=100,9.5", "bbox must be"},
		{"/v1/map/features?city=samui&bbox=west,9.4,100.2,9.6", "invalid bbox"},
		{"/v1/map/features?city=samui&bbox=100,9.4,100.2,9.6&zoom=23", "invalid bbox or zoom"},
		{"/v1/feature/test?city=unknown", "unsupported city"},
	} {
		resp := request(app, "GET", tc.path, "")
		if resp.Code != 400 || !strings.Contains(resp.Body.String(), tc.message) {
			t.Errorf("%s: %d %s", tc.path, resp.Code, resp.Body)
		}
	}
}

func TestPetersburgContourPreservesLegacyCard(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	h, ok := index.Find("Невский проспект, 28, Санкт-Петербург")
	if !ok || h.Lat == nil || h.Lon == nil {
		t.Fatal("missing building fixture")
	}
	dir := t.TempDir()
	x, y := *h.Lon, *h.Lat
	polygon, err := json.Marshal([][][]float64{{{x - .0001, y - .0001}, {x + .0001, y - .0001}, {x + .0001, y + .0001}, {x - .0001, y + .0001}, {x - .0001, y - .0001}}})
	if err != nil {
		t.Fatal(err)
	}
	collection := citymap.FeatureCollection{Type: "FeatureCollection", Features: []citymap.Feature{
		{Type: "Feature", ID: "spb-linked", Geometry: citymap.Geometry{Type: "Polygon", Coordinates: polygon}, Properties: citymap.Properties{Address: h.Address, Source: "OpenStreetMap"}},
		{Type: "Feature", ID: "spb-wrong", Geometry: citymap.Geometry{Type: "Point", Coordinates: json.RawMessage(`[30.40,59.90]`)}, Properties: citymap.Properties{LegacyID: h.ID(), Name: h.Name, Source: "OpenStreetMap"}},
	}}
	data, err := json.Marshal(collection)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "spb.geojson"), data, 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, index, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	detail, ok := m.Detail("spb", "spb-linked")
	got, hasCard := detail.House.(houses.House)
	if !ok || detail.Status != "known" || !hasCard || got.ID() != h.ID() {
		t.Fatal(detail)
	}
	if _, ok := m.Feature("spb", "spb-legacy-"+h.ID()); ok {
		t.Fatal("duplicate marker at linked polygon")
	}
	wrong, ok := m.Detail("spb", "spb-wrong")
	if !ok || wrong.Status != "metadata_only" || wrong.House != nil {
		t.Fatal(wrong)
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

func TestSamuiEnrichedCardAndFeedReadOnly(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(`{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Example Hotel","address":"25 Shore Road","source":"OpenStreetMap"}},{"type":"Feature","id":"samui-osm-way-2","geometry":{"type":"Point","coordinates":[100.01,9.5]},"properties":{"name":"Other Hotel","source":"OpenStreetMap"}}]}`), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	calls := 0
	fn := func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		stage("research")
		calls++
		return citymap.ResearchResult{Facts: map[string]citymap.Fact{"purpose": {Value: "Hotel", Source: citymap.Source{URL: "https://official.example"}, CheckedAt: "2026-12-30T10:00:00Z"}}, PhotoAttempted: true, Photo: &citymap.LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/F.jpg/960px-F.jpg", Page: "https://commons.wikimedia.org/wiki/File:F.jpg", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: "2026-12-30T10:00:00Z", Author: "Public Photographer", Lat: req.Lat, Lon: req.Lon}}, nil
	}
	if err := m.EnableFullResearch(t.TempDir(), 5, 5, fn); err != nil {
		t.Fatal(err)
	}
	fake := &fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}
	app := New(nil, fake, nil, nil, "", nil, m)
	if r := request(app, "GET", "/v1/city/houses?city=samui", ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"houses":[]`) {
		t.Fatal(r.Code, r.Body)
	}
	if _, code, _ := m.Start(context.Background(), "samui", "samui-osm-way-1", "u"); code != 202 {
		t.Fatal(code)
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		d, _ := m.Detail("samui", "samui-osm-way-1")
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	r := request(app, "GET", "/v1/city/houses?city=samui&limit=1", "")
	var page struct {
		Houses []houses.House
		Total  int
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Houses) != 1 || page.Houses[0].Purpose.Now != "Hotel" || page.Houses[0].Photo == nil || !strings.Contains(page.Houses[0].Illustration, "/v1/illustration/samui-") {
		t.Fatal(r.Code, r.Body)
	}
	h := page.Houses[0]
	if h.ResearchInfo["purpose"].Source.URL != "https://official.example" || h.FeatureID != "samui-osm-way-1" || h.Photo.Author != "Public Photographer" {
		t.Fatal(h)
	}
	if r := request(app, "GET", "/v1/house?city=samui&address=Example+Hotel", ""); r.Code != 200 || !strings.Contains(r.Body.String(), h.ID()) {
		t.Fatal(r.Code, r.Body)
	}
	if r := request(app, "GET", h.Illustration, ""); r.Code != 204 {
		t.Fatal(r.Code, r.Body)
	}
	if r := request(app, "POST", h.Illustration, ""); r.Code != 401 || fake.started != 0 {
		t.Fatal("unauthenticated paid drawing", r.Code, fake.started)
	}
	if r := request(app, "GET", "/v1/city/houses?city=samui&limit=101", ""); r.Code != 400 {
		t.Fatal(r.Code)
	}
	if r := request(app, "GET", "/v1/city/houses?city=samui&offset=1&limit=1", ""); r.Code != 200 || !strings.Contains(r.Body.String(), `"houses":[]`) {
		t.Fatal(r.Code, r.Body)
	}
	if calls != 1 {
		t.Fatal("GET triggered research", calls)
	}
}

func TestResearchTraceOwnerOnly(t *testing.T) {
	dir := t.TempDir()
	snapshot := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Example Hotel","source":"OpenStreetMap"}},{"type":"Feature","id":"samui-osm-way-2","geometry":{"type":"Point","coordinates":[100.01,9.5]},"properties":{"name":"Other Hotel","source":"OpenStreetMap"}}]}`
	if err := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(snapshot), 0600); err != nil {
		t.Fatal(err)
	}
	m, err := citymap.Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := m.EnableFullResearch(t.TempDir(), 1, 1, func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		stage("research")
		req.Trace.RawAnswer(`{"facts":[{"field":"purpose","value":"Hotel","url":"https://official.example/hotel","excerpt":"Example Hotel"}]}`)
		stage("checking_sources")
		req.Trace.Facts([]citymap.TraceFact{{Field: "purpose", Value: "Hotel", Decision: "ai_found", Confidence: "ai_found", Reason: "accepted_ai_found"}})
		return citymap.ResearchResult{Facts: map[string]citymap.Fact{"purpose": (citymap.Fact{Value: "Hotel", Source: citymap.Source{URL: "https://official.example"}, CheckedAt: "2026-12-30T10:00:00Z"}).WithProvenance(false)}}, nil
	}); err != nil {
		t.Fatal(err)
	}
	if _, code, _ := m.Start(context.Background(), "samui", "samui-osm-way-1", "u"); code != 202 {
		t.Fatal(code)
	}
	deadline := time.Now().Add(2 * time.Second)
	var id string
	for {
		page, _ := m.TraceList("samui", "samui-osm-way-1", 0, 10)
		if len(page.Runs) == 1 && page.Runs[0].Status == "partial" {
			id = page.Runs[0].RunID
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(page)
		}
		time.Sleep(time.Millisecond)
	}
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	t.Cleanup(func() { http.DefaultTransport = original })
	visitors, err := auth.New([]auth.Provider{auth.Yandex("id", "secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if err != nil {
		t.Fatal(err)
	}
	app := New(nil, nil, nil, nil, "", visitors, m)
	signIn := func(person string) string {
		sum := sha256.Sum256([]byte("verifier"))
		start := request(app, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
		page, _ := url.Parse(start.Header().Get("Location"))
		back := request(app, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(page.Query().Get("state")), "")
		page, _ = url.Parse(back.Header().Get("Location"))
		body, _ := json.Marshal(map[string]string{"ticket": page.Query().Get("signin"), "verifier": "verifier"})
		response := request(app, "POST", "/v1/auth/session", string(body))
		var result struct{ Session string }
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || result.Session == "" {
			t.Fatal(response.Code, response.Body)
		}
		return result.Session
	}
	get := func(path, session string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("GET", path, nil)
		if session != "" {
			req.Header.Set("Authorization", "Bearer "+session)
		}
		out := httptest.NewRecorder()
		app.ServeHTTP(out, req)
		return out
	}
	list := "/v1/feature/samui-osm-way-1/research/traces?city=samui"
	detail := "/v1/feature/samui-osm-way-1/research/traces/" + id + "?city=samui"
	for _, path := range []string{list, detail} {
		for _, session := range []string{"", "forged"} {
			if out := get(path, session); out.Code != 401 || strings.Contains(out.Body.String(), "raw_ai_answer") {
				t.Fatal(out.Code, out.Body)
			}
		}
	}
	user := signIn("not-owner")
	if out := get(detail, user); out.Code != 403 || strings.Contains(out.Body.String(), "raw_ai_answer") {
		t.Fatal(out.Code, out.Body)
	}
	owner := signIn("owner")
	for _, session := range []string{"", "forged"} {
		if out := get("/v1/research/quota", session); out.Code != 401 {
			t.Fatal(out.Code, out.Body)
		}
	}
	if out := get("/v1/research/quota?owner=true", user); out.Code != 200 || !strings.Contains(out.Body.String(), `"unlimited":false`) || !strings.Contains(out.Body.String(), `"personal_remaining":1`) || !strings.Contains(out.Body.String(), `"global_remaining":0`) || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(out.Code, out.Body)
	}
	if out := get("/v1/research/quota", owner); out.Code != 200 || !strings.Contains(out.Body.String(), `"unlimited":true`) || strings.Contains(out.Body.String(), "personal_remaining") {
		t.Fatal(out.Code, out.Body)
	}
	if out := get(list, owner); out.Code != 200 || !strings.Contains(out.Body.String(), id) || strings.Contains(out.Body.String(), "raw_ai_answer") || out.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(out.Code, out.Body)
	}
	if out := get(detail, owner); out.Code != 200 || !strings.Contains(out.Body.String(), "raw_ai_answer") || !strings.Contains(out.Body.String(), "saved_facts") || !strings.Contains(out.Body.String(), "ai_found") {
		t.Fatal(out.Code, out.Body)
	}
	if out := get("/v1/feature/samui-osm-way-2/research/traces/"+id+"?city=samui", owner); out.Code != 404 {
		t.Fatal(out.Code, out.Body)
	}
	if out := get("/v1/feature/samui-osm-way-2/research/traces?city=samui", owner); out.Code != 200 || !strings.Contains(out.Body.String(), `"runs":[]`) {
		t.Fatal(out.Code, out.Body)
	}
	// The public feature response must not include private raw trace.
	if out := get("/v1/feature/samui-osm-way-1?city=samui", ""); out.Code != 200 || strings.Contains(out.Body.String(), "raw_ai_answer") {
		t.Fatal(out.Code, out.Body)
	}
	// Even a real visitor session with forged role headers/query/body cannot
	// bypass the exhausted shared pool. The owner can start the same object.
	post := func(session string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/v1/feature/samui-osm-way-2/research?city=samui&owner=true", strings.NewReader(`{"owner":true}`))
		req.Header.Set("Authorization", "Bearer "+session)
		req.Header.Set("X-Owner", "true")
		out := httptest.NewRecorder()
		app.ServeHTTP(out, req)
		return out
	}
	if out := post(user); out.Code != 429 || !strings.Contains(out.Body.String(), `"reason":"daily_limit"`) || !strings.Contains(out.Body.String(), `"global_remaining":0`) {
		t.Fatal(out.Code, out.Body)
	}
	if out := post(owner); out.Code != 202 || !strings.Contains(out.Body.String(), `"unlimited":true`) {
		t.Fatal(out.Code, out.Body)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		d, _ := m.Detail("samui", "samui-osm-way-2")
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}

	managedPost := func(session, accuracy string) *httptest.ResponseRecorder {
		req := httptest.NewRequest("POST", "/v1/feature/samui-osm-way-2/research?city=samui&owner=true&algorithm=managed&accuracy="+accuracy, strings.NewReader(`{"owner":true}`))
		req.Header.Set("Authorization", "Bearer "+session)
		req.Header.Set("X-Owner", "true")
		out := httptest.NewRecorder()
		app.ServeHTTP(out, req)
		return out
	}
	if out := managedPost(owner, "strict"); out.Code != 503 || !strings.Contains(out.Body.String(), `"managed_retrieval_disabled"`) {
		t.Fatal(out.Code, out.Body)
	}
	m.EnableManagedRetrieval(true)
	if out := get("/v1/research/quota", user); out.Code != 200 || !strings.Contains(out.Body.String(), `"managed_retrieval_available":false`) {
		t.Fatal(out.Code, out.Body)
	}
	if out := get("/v1/research/quota", owner); out.Code != 200 || !strings.Contains(out.Body.String(), `"managed_retrieval_available":true`) {
		t.Fatal(out.Code, out.Body)
	}
	if out := managedPost(user, "strict"); out.Code != 403 || !strings.Contains(out.Body.String(), `"managed_retrieval_owner_only"`) {
		t.Fatal(out.Code, out.Body)
	}
	if out := managedPost(owner, "anything"); out.Code != 400 || !strings.Contains(out.Body.String(), `"unsupported_research_accuracy"`) {
		t.Fatal(out.Code, out.Body)
	}
	if out := managedPost(owner, "expanded"); out.Code != 202 || !strings.Contains(out.Body.String(), `"research_accuracy":"expanded"`) {
		t.Fatal(out.Code, out.Body)
	}
	deadline = time.Now().Add(2 * time.Second)
	for {
		d, _ := m.Detail("samui", "samui-osm-way-2")
		if d.Status == "partial" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}

}
