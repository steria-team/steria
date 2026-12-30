package httpapi

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"net/url"
	"os"
	"path/filepath"
	"testing"
)

func TestActualArchitectWorks(t *testing.T) {
	packs := os.Getenv("ARCHITECT_ACTUAL_PACKS")
	if packs == "" {
		t.Skip("optional actual pack smoke")
	}
	dir := t.TempDir()
	for _, city := range []string{"msk", "bangkok"} {
		if e := os.Symlink(filepath.Join(packs, city+".pack"), filepath.Join(dir, city+".pack")); e != nil {
			t.Fatal(e)
		}
		raw, e := os.ReadFile("../../map-data/" + city + "-architects.json")
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(filepath.Join(dir, city+"-architects.json"), raw, 0600); e != nil {
			t.Fatal(e)
		}
	}
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	handler := New(nil, nil, nil, nil, "", nil, m)
	for _, tc := range []struct {
		city, name string
		count      int
	}{
		{"msk", "Фёдор Осипович Шехтель", 6},
		{"bangkok", "Joachim Grassi", 1},
	} {
		q := "?city=" + tc.city + "&name=" + url.QueryEscape(tc.name)
		r := request(handler, "GET", "/v1/architect"+q, "")
		var got citymap.ArchitectWorks
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &got) != nil || len(got.Works) != tc.count || got.IdentityStatus != "unresolved_source_label" || got.BiographyStatus != "unavailable" {
			t.Fatal(tc.city, r.Code, r.Body)
		}
		for _, h := range got.Works {
			if h.CityID != tc.city || h.Architect == nil || h.ResearchInfo["architect"].Source.URL == "" || h.ResearchInfo["architect"].IsVerified() {
				t.Fatal(h)
			}
		}
		for _, method := range []string{"GET", "POST"} {
			if r = request(handler, method, "/v1/architect/biography"+q, ""); r.Code != 404 {
				t.Fatal(method, r.Code, r.Body)
			}
		}
		t.Logf("%s %s: %d exact source-credit matches, identity not established", tc.city, tc.name, len(got.Works))
	}
	for _, q := range []string{"city=samui&name=Joachim+Grassi", "city=msk&name=Joachim+Grassi", "city=bangkok&name=Grassi"} {
		if r := request(handler, "GET", "/v1/architect?"+q, ""); r.Code != 404 {
			t.Fatal(r.Code, r.Body)
		}
	}
}
func TestCityArchitectUnavailable(t *testing.T) {
	handler := New(nil, nil, nil, nil, "", nil)
	for _, tc := range []struct {
		method, path string
		code         int
	}{
		{"GET", "/v1/architect?city=samui&name=test", 404},
		{"GET", "/v1/architect?city=samui", 400},
		{"GET", "/v1/architect?city=bogus&name=test", 400},
		{"POST", "/v1/architect/biography?city=samui&name=test", 404},
	} {
		if r := request(handler, tc.method, tc.path, ""); r.Code != tc.code {
			t.Fatal(tc, r.Code, r.Body)
		}
	}
}
