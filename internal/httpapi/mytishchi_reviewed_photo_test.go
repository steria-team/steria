package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestMytishchiReviewedPhotoHTTP(t *testing.T) {
	proxy := newPhotoProxy(nil)
	if _, e := proxy.fetch(context.Background(), &houses.Photo{LocalAsset: "../bad"}); e == nil {
		t.Fatal("invalid local photo fetched")
	}
	dir := t.TempDir()
	input := writeFixture(t, dir, "moscow.json", `{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-way-1","geometry":{"type":"Polygon","coordinates":[[[37.61,55.75],[37.6101,55.75],[37.6101,55.7501],[37.61,55.7501],[37.61,55.75]]]},"properties":{"address":"улица Мира, 10","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`)
	for _, o := range []citymap.PackBuildOptions{
		{City: "msk", Input: input, OutputDir: dir, Snapshot: "2027-01-01T00:04:00Z"},
		{City: "msk", Input: "../../map-data/mytishchi/mytishchi.geojson.gz", OutputDir: filepath.Join(dir, "mytishchi"), Snapshot: "2027-01-01T00:04:00Z", Mytishchi: true},
	} {
		if e := citymap.BuildMetroPack(o); e != nil {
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
	t.Setenv("PUBLIC_READ_ONLY_ENABLED", "true")
	t.Setenv("PUBLIC_READ_ONLY_EMERGENCY_OFF", "false")
	visitors := localVisitors(t)
	owner, guest := visitorSession(t, visitors, "owner"), visitorSession(t, visitors, "visitor")
	var free, paid, network atomic.Int32
	m.SetUnifiedFreeProvider(func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		free.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected free provider")
	})
	if e = m.EnableUnifiedResearch(t.TempDir(), 5, 100, 200000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		paid.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected paid provider")
	}); e != nil {
		t.Fatal(e)
	}
	original := http.DefaultTransport
	http.DefaultTransport = publicTransport(func(*http.Request) (*http.Response, error) {
		network.Add(1)
		return nil, fmt.Errorf("unexpected network")
	})
	defer func() { http.DefaultTransport = original }()
	app := NewOwnerOnlyDefault(nil, nil, nil, nil, "", visitors, m)
	// Actual reviewed year evidence is preserved by both real HTTP roles.
	// Accuracy changes never initiate a lookup, and candidates remain a
	// separate contextual register, including when the same card has a photo.
	for _, tc := range []struct {
		id, year, possible string
		conflict           bool
		sourceCount        int
	}{
		{"msk-osm-way-41749478", "1988", "", false, 0},
		{"msk-osm-way-643163581", "2017", "", false, 0},
		{"msk-osm-way-371905930", "", "", true, 2},
		{"msk-osm-way-52073287", "", "1932", false, 1},
		{"msk-osm-way-51818271", "", "1975", false, 1},
		{"msk-osm-way-92220073", "", "1997", false, 1},
		{"msk-osm-way-37517097", "", "", true, 2},
		{"msk-osm-way-654423995", "", "", false, 0},
	} {
		for _, mode := range []string{"expanded", "balanced", "strict", "expanded"} {
			path := "/v1/building-research/" + tc.id + "?city=msk&accuracy=" + mode
			ow := sessionRequest(app, "GET", path, owner)
			gw := sessionRequest(app, "GET", path, guest)
			a := readAPIResponse[citymap.UnifiedDetail](t, ow, 200)
			g := readAPIResponse[publicUnifiedDTO](t, gw, 200)
			ay, gy := a.BuildingFacts["years"], g.BuildingFacts["years"]
			ac, gc := a.BuildingFacts["year_candidate"], g.BuildingFacts["year_candidate"]
			if a.Accuracy != mode || g.Accuracy != mode || !reflect.DeepEqual(a.FilteredFields, g.FilteredFields) ||
				ay.Value != gy.Value || ay.Confidence != gy.Confidence || ac.Value != gc.Value || ac.Confidence != gc.Confidence || ac.Conflict != gc.Conflict || len(ac.Sources) != len(gc.Sources) {
				t.Fatal(tc.id, mode, a.BuildingFacts, g.BuildingFacts)
			}
			if g.EntryAvailable || g.SearchAvailable || g.FreeSearchAvailable || g.Reason != "public_read_only" {
				t.Fatal("guest search enabled", tc.id, mode, g.Reason)
			}
			wantYear := tc.year
			if mode == "strict" {
				wantYear = ""
			}
			if gy.Value != wantYear {
				t.Fatal("year mismatch", tc.id, mode, gy)
			}
			if mode == "expanded" {
				if gc.Value != tc.possible || gc.Conflict != tc.conflict || len(gc.Sources) != tc.sourceCount {
					t.Fatal("contextual candidate mismatch", tc.id, gc)
				}
				for _, source := range gc.Sources {
					if source.Source.URL == "" || source.Confidence != "source_reported" || source.Precision != "source_year_candidate" || source.Verified == nil || *source.Verified {
						t.Fatal("invalid contextual provenance", source)
					}
				}
				if tc.year != "" && containsPublicKey(a.MissingFields, "years") {
					t.Fatal("known year searched", tc.id)
				}
			} else if gc.Value != "" || gc.Conflict || len(gc.Sources) != 0 || tc.sourceCount > 0 && !containsPublicKey(g.FilteredFields, "year_candidate") {
				t.Fatal("candidate leaked", tc.id, mode, gc, g.FilteredFields)
			}
			if tc.sourceCount > 0 && !containsPublicKey(a.MissingFields, "years") {
				t.Fatal("contextual candidate suppressed year search", tc.id)
			}
			if containsPublicKey(a.MissingFields, "year_candidate") || containsPublicKey(a.FoundFields, "year_candidate") {
				t.Fatal("contextual field promoted to search target", tc.id)
			}
		}
	}

	// Citywide wave: known year, near and unaddressed candidates, corroboration
	// and a differing source-reported construction year with retained OSM year.
	for _, tc := range []struct{ id, year, candidate, milestone, guid string }{
		{"msk-osm-relation-12511483", "2020", "", "2020-01-15", "25021a37-8eb7-44be-af91-86959e5f2506"},
		{"msk-osm-relation-17368964", "", "2022", "2023-01-10", "1e6cb674-d677-4a9b-8a9e-fd1d52b1237b"},
		{"msk-osm-way-111477881", "", "1974", "", "69864260-a77f-49ff-b07d-2204cfe1781a"},
		{"msk-osm-relation-12731125", "2016", "", "", "28cc2d5f-b501-4d26-9997-131ac1803645"},
		{"msk-osm-relation-7374378", "2018", "2017", "", "4f04a193-a6a1-42d6-a72c-16401d566149"},
	} {
		for _, mode := range []string{"expanded", "balanced", "strict", "expanded"} {
			path := "/v1/building-research/" + tc.id + "?city=msk&accuracy=" + mode
			a := readAPIResponse[citymap.UnifiedDetail](t, sessionRequest(app, "GET", path, owner), 200)
			g := readAPIResponse[publicUnifiedDTO](t, sessionRequest(app, "GET", path, guest), 200)
			if g.SearchAvailable || g.FreeSearchAvailable || g.EntryAvailable || g.Reason != "public_read_only" {
				t.Fatal("guest search opened", tc.id)
			}
			year, candidate, milestone := tc.year, tc.candidate, tc.milestone
			if mode == "strict" {
				year = ""
			}
			if mode != "expanded" {
				candidate = ""
				milestone = ""
			}
			for key, want := range map[string]string{"years": year, "year_candidate": candidate, "osm_start_date_milestone": milestone} {
				if a.BuildingFacts[key].Value != want || g.BuildingFacts[key].Value != want {
					t.Fatal("citywide HTTP projection", tc.id, mode, key, want, a.BuildingFacts[key], g.BuildingFacts[key])
				}
			}
			if mode == "expanded" {
				field := "years"
				if tc.candidate != "" {
					field = "year_candidate"
				}
				found := false
				for _, src := range g.BuildingFacts[field].Sources {
					if src.Source.SourceID == tc.guid && src.Confidence == "source_reported" && src.Verified != nil && !*src.Verified {
						found = true
					}
				}
				if !found {
					t.Fatal("registry provenance missing", tc.id, g.BuildingFacts[field])
				}
				if tc.milestone != "" && (len(g.BuildingFacts["osm_start_date_milestone"].Sources) != 1 || !strings.Contains(g.BuildingFacts["osm_start_date_milestone"].Sources[0].Source.Title, "не год постройки")) {
					t.Fatal("OSM date semantics lost", tc.id)
				}
			}
			if containsPublicKey(a.MissingFields, "years") != (year == "") || containsPublicKey(a.MissingFields, "year_candidate") || containsPublicKey(a.MissingFields, "osm_start_date_milestone") {
				t.Fatal("search semantics changed", tc.id, mode, a.MissingFields)
			}
		}
	}

	for _, id := range []string{"msk-osm-way-137207963", "msk-osm-way-371905930", "msk-osm-way-49696071", "msk-osm-way-643163581"} {
		var baseline []byte
		for _, token := range []string{owner, guest} {
			r := sessionRequest(app, "GET", "/v1/feature/"+id+"?city=msk", token)
			var d struct {
				House houses.House `json:"house"`
			}
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil || d.House.Photo == nil {
				t.Fatal(id, r.Code, r.Body)
			}
			photo := d.House.Photo
			if photo.VisualScope == "" || photo.CaptureDate == "" || photo.CurrentAppearanceVerified == nil || *photo.CurrentAppearanceVerified || photo.LicenseURL == "" || photo.Author == "" || !strings.HasPrefix(photo.Page, "https://commons.wikimedia.org/wiki/File:") {
				t.Fatal(photo)
			}
			if id == "msk-osm-way-643163581" && !strings.Contains(photo.VisualScope, "строительства") {
				t.Fatal("historical context omitted")
			}
			if strings.Contains(r.Body.String(), "local_asset") {
				t.Fatal("local asset marker leaked")
			}
			r = sessionRequest(app, "GET", photo.URL, token)
			if r.Code != 200 || r.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(r.Header().Get("Link"), photo.LicenseURL) || !strings.Contains(r.Header().Get("Link"), photo.Page) || !bytes.HasPrefix(r.Body.Bytes(), []byte{0xff, 0xd8}) {
				t.Fatal(id, r.Code, r.Header(), r.Body.Len())
			}
			if baseline == nil {
				baseline = append([]byte(nil), r.Body.Bytes()...)
			} else if !bytes.Equal(baseline, r.Body.Bytes()) {
				t.Fatal("guest image differs")
			}
			if r := sessionRequest(app, http.MethodPost, photo.URL, guest); r.Code == 200 || r.Code == 202 {
				t.Fatal("guest can mutate photo", r.Code)
			}
		}
	}
	if free.Load() != 0 || paid.Load() != 0 || network.Load() != 0 {
		t.Fatal("read invoked provider/network", free.Load(), paid.Load(), network.Load())
	}
	if r := sessionRequest(app, "GET", "/v1/photo/0123456789abcdef", guest); r.Code != 404 {
		t.Fatal(r.Code)
	}
}
