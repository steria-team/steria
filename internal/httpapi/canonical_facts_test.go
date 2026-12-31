package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestCanonicalHTTPSharedAcrossSignedInUsers(t *testing.T) {
	dir := t.TempDir()
	src := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Example Pavilion","address":"25 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}},{"type":"Feature","id":"samui-osm-way-2","geometry":{"type":"Point","coordinates":[100.01,9.5]},"properties":{"name":"Example Courthouse","address":"26 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/2"}}]}`
	if e := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(src), 0600); e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	calls := make(chan struct{}, 2)
	photos := make(chan struct{}, 2)
	releasePhoto := make(chan struct{})
	if e = m.EnableFullResearch(filepath.Join(dir, "journal"), 10, 3, func(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		if req.PhotoOnly {
			photos <- struct{}{}
			<-releasePhoto
			return citymap.ResearchResult{PhotoAttempted: true}, nil
		}
		calls <- struct{}{}
		return citymap.ResearchResult{PhotoAttempted: true, Facts: map[string]citymap.Fact{"purpose": citymap.Fact{Value: "Museum", Source: citymap.Source{URL: "https://example.org/museum"}, CheckedAt: "2026-12-30T00:00:00Z"}.WithProvenance(true)}}, nil
	}); e != nil {
		t.Fatal(e)
	}
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	t.Cleanup(func() { http.DefaultTransport = original })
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
		body, _ := json.Marshal(map[string]string{"ticket": page.Query().Get("signin"), "verifier": "verifier"})
		res := request(app, "POST", "/v1/auth/session", string(body))
		var token struct{ Session string }
		if res.Code != 200 || json.Unmarshal(res.Body.Bytes(), &token) != nil || token.Session == "" {
			t.Fatal(res.Code, res.Body)
		}
		return token.Session
	}
	one, two := sign("visitor-one"), sign("visitor-two")
	if one == two {
		t.Fatal("same token")
	}
	do := func(method, path, token string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, nil)
		r.Header.Set("Authorization", "Bearer "+token)
		out := httptest.NewRecorder()
		app.ServeHTTP(out, r)
		return out
	}
	path := "/v1/feature/samui-osm-way-1?city=samui"
	if r := do("POST", "/v1/feature/samui-osm-way-1/research?city=samui", one); r.Code != 202 {
		t.Fatal(r.Code, r.Body)
	}
	<-calls
	deadline := time.Now().Add(3 * time.Second)
	var found map[string]houses.BuildingFact
	for {
		r := do("GET", path, two)
		var body struct {
			BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
		}
		if r.Code == 200 && json.Unmarshal(r.Body.Bytes(), &body) == nil && body.BuildingFacts["purpose"].Value == "Museum" {
			found = body.BuildingFacts
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(r.Code, r.Body)
		}
		time.Sleep(time.Millisecond)
	}
	again := do("GET", path, one)
	var body struct {
		BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
	}
	if again.Code != 200 || json.Unmarshal(again.Body.Bytes(), &body) != nil {
		t.Fatal(again.Code, again.Body)
	}
	a, _ := json.Marshal(found)
	b, _ := json.Marshal(body.BuildingFacts)
	if string(a) != string(b) {
		t.Fatal(string(a), string(b))
	}
	if r := do("POST", "/v1/feature/samui-osm-way-1/research?city=samui", two); r.Code != 200 {
		t.Fatal(r.Code, r.Body)
	}
	if len(calls) != 0 {
		t.Fatal("duplicate external lookup")
	}
	photoPath := "/v1/feature/samui-osm-way-2?city=samui"
	for _, x := range []struct{ path, token string }{{photoPath, one}, {photoPath + "&auto_photo=1", ""}, {photoPath + "&auto_photo=1", "forged"}} {
		if r := do("GET", x.path, x.token); r.Code != 200 || len(photos) != 0 {
			t.Fatal(r.Code, r.Body)
		}
	}
	for _, token := range []string{one, two} {
		r := do("GET", photoPath+"&auto_photo=1", token)
		if r.Code != 200 || len(photos) != 0 || len(calls) != 0 {
			t.Fatal(r.Code, r.Body)
		}
		var d citymap.Detail
		if json.Unmarshal(r.Body.Bytes(), &d) != nil || d.PhotoStatus != "not_tried" || d.AutoPhotoAvailable == nil || *d.AutoPhotoAvailable || d.PhotoSearchAvailable == nil || *d.PhotoSearchAvailable {
			t.Fatal(d)
		}
		if p := do("POST", "/v1/feature/samui-osm-way-2/photo?city=samui", token); p.Code != 403 {
			t.Fatal(p.Code, p.Body)
		}
	}
	owner := sign("owner")
	if r := do("GET", photoPath+"&auto_photo=1", owner); r.Code != 200 || len(photos) != 0 {
		t.Fatal(r.Code, r.Body)
	}
	if r := do("POST", "/v1/feature/samui-osm-way-2/photo?city=samui", owner); r.Code != 428 {
		t.Fatal(r.Code, r.Body)
	}
	if r := do("POST", "/v1/feature/samui-osm-way-2/photo?city=samui", ""); r.Code != 401 {
		t.Fatal(r.Code, r.Body)
	}
	if len(photos) != 0 {
		t.Fatal("photo dispatched without explicit owner intent")
	}
	close(releasePhoto)

}
