package httpapi

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

func TestPublicSPBFeedExactCompiledCatalog(t *testing.T) {
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load("", idx)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	s := localVisitors(t)
	owner, guest := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	original := http.DefaultTransport
	http.DefaultTransport = publicTransport(func(*http.Request) (*http.Response, error) {
		t.Fatal("provider contacted by SPB feed")
		return nil, fmt.Errorf("forbidden")
	})
	defer func() { http.DefaultTransport = original }()
	illustrator := &fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}
	purposes := &fakePurposes{status: pictures.Ready}
	app := newAPIMode(idx, illustrator, nil, purposes, "", s, true, true, nil, m)
	root := "/v1/city/houses?city=spb"
	first := readAPIResponse[publicSPBFeedDTO](t, request(app, "GET", root+"&offset=0&limit=6", ""), 200)
	if first.Total != 7 || len(first.Houses) != 6 || first.NextOffset == nil || *first.NextOffset != 6 {
		t.Fatal(first)
	}
	second := readAPIResponse[publicSPBFeedDTO](t, request(app, "GET", root+"&offset=6&limit=6", ""), 200)
	if second.Total != 7 || len(second.Houses) != 1 || second.NextOffset != nil {
		t.Fatal(second)
	}
	all := append(append([]publicSPBFeedHouse{}, first.Houses...), second.Houses...)
	for i, row := range all {
		h, ok := idx.ByID(publicSPBCuratedIDs[i])
		if !ok || row.LegacyID != h.ID() || row.LegacyID != publicSPBCuratedIDs[i] || row.CityID != "spb" || row.Address != h.Address || !reflect.DeepEqual(row.Lat, h.Lat) || !reflect.DeepEqual(row.Lon, h.Lon) || row.Photo != nil || row.Illustration != "" || row.IllustrationBeta != "" || len(row.BuildingFacts) == 0 {
			t.Fatalf("exact row %d mismatch: %+v", i, row)
		}
		if f := row.BuildingFacts["years"]; h.Years != nil && (f.Value == "" || f.Confidence != "source_reported") {
			t.Fatalf("lost attributed year %d: %+v", i, f)
		}
	}
	for _, p := range []string{root, root + "&offset=0&limit=6"} {
		a, b := request(app, "GET", p, ""), sessionRequest(app, "GET", p, guest)
		if a.Code != 200 || b.Code != 200 || a.Body.String() != b.Body.String() || a.Header().Get("X-Data-Attribution") == "" || !strings.Contains(a.Header().Get("Cache-Control"), "no-store") || !strings.Contains(a.Header().Get("Vary"), "Authorization") {
			t.Fatal(a.Code, b.Code, a.Header(), a.Body)
		}
		if strings.Contains(a.Body.String(), "photo_reference") || strings.Contains(a.Body.String(), `"photo"`) || strings.Contains(a.Body.String(), "illustration") || strings.Contains(a.Body.String(), "purpose_url") {
			t.Fatal("guest private field", a.Body)
		}
	}
	for _, limit := range []string{"-1", "0", "101", "bad"} {
		if w := request(app, "GET", root+"&limit="+limit, ""); w.Code != 400 {
			t.Fatal(limit, w.Code)
		}
	}
	for _, offset := range []string{"-1", "bad"} {
		if w := request(app, "GET", root+"&offset="+offset, ""); w.Code != 400 {
			t.Fatal(offset, w.Code)
		}
	}
	if w := request(app, "GET", root+"&limit=6&limit=7", ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
	empty := readAPIResponse[publicSPBFeedDTO](t, request(app, "GET", root+"&offset=9999999&limit=6", ""), 200)
	if empty.Houses == nil || len(empty.Houses) != 0 || empty.Total != 7 || empty.NextOffset != nil {
		t.Fatal(empty)
	}
	full := readAPIResponse[publicSPBFeedDTO](t, request(app, "GET", root+"&limit=100", ""), 200)
	if !reflect.DeepEqual(full.Houses, all) {
		t.Fatal("page order unstable")
	}
	w := request(app, "HEAD", root, "")
	if w.Code != 200 || w.Body.Len() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	// Owner and old private behavior are unchanged: this is a guest-only feed.
	if w = sessionRequest(app, "GET", root, owner); w.Code != 400 {
		t.Fatal("owner feed changed", w.Code, w.Body)
	}
	private := newAPIMode(idx, illustrator, nil, purposes, "", s, true, false, nil, m)
	if w = sessionRequest(private, "GET", root, owner); w.Code != 400 {
		t.Fatal("private feed changed", w.Code, w.Body)
	}
	if w = request(private, "GET", root, ""); w.Code != 401 {
		t.Fatal("private gate", w.Code)
	}
	if w = sessionRequest(app, "POST", root, guest); w.Code != 403 {
		t.Fatal("guest write", w.Code)
	}
	if illustrator.calls != 0 || illustrator.started != 0 || purposes.started != 0 {
		t.Fatal("unexpected provider/work")
	}
	t.Logf("SPB 7 exact curated IDs resolve; pages 6+1; no media disclosed")
}
func TestPublicSPBFeedCatalogUnavailable(t *testing.T) {
	for _, index := range []*houses.Index{nil, {}} {
		w := httptest.NewRecorder()
		r := httptest.NewRequest("GET", "/v1/city/houses?city=spb", nil)
		servePublicSPBFeed(w, r, index, nil)
		if w.Code != 503 || strings.Contains(w.Body.String(), "houses") || !json.Valid(w.Body.Bytes()) {
			t.Fatal("corrupt index not distinguished", w.Code, w.Body)
		}
	}
	// A test handler without production's optional index fails closed.
	never := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("raw owner handler entered") })
	app := publicReadOnlyHandler(never, never, nil, nil)
	if w := request(app, "GET", "/v1/city/houses?city=spb", ""); w.Code != 503 {
		t.Fatal(w.Code)
	}
}
