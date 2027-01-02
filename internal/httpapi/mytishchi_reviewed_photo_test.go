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

	// Four supplemental dated/qualified source facts and one court without a year.
	for _, tc := range []struct{ id, year, precision, candidate, rawAddress, sourceURL string }{
		{"msk-osm-way-143812937", "конец XIX – начало XX вв.", "source_construction_period_current_building", "", "Мытищи, Ульяновская улица, 79", "https://mosreg.ru/download/document/1361144"},
		{"msk-osm-way-995878022", "1910-е годы", "source_construction_period_current_building", "", "Мытищи, Железнодорожная улица, 55", "https://mosreg.ru/download/document/1361771"},
		{"msk-osm-way-1555328948", "1949", "source_building_year", "Мытищи, 1-й проезд Матросова, 3", "", "https://tochno.st/datasets/gisgkh"},
		{"msk-osm-way-395004956", "1896–1898", "construction_year_range", "Мытищи, улица Колонцова, строение 4/95", "", "https://mosreg.ru/download/document/1133269"},
		{"msk-osm-way-127293015", "", "", "Мытищи, улица Колонцова, 15", "Мытищи, улица Абрамова, 1/15", "https://mitishy--mo.sudrf.ru/modules.php?name=info_court&rid=1"},
	} {
		for _, role := range []string{owner, guest} {
			r := sessionRequest(app, "GET", "/v1/feature/"+tc.id+"?city=msk", role)
			var detail struct{ House houses.House }
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &detail) != nil || detail.House.Address != tc.rawAddress || detail.House.Photo == nil {
				t.Fatal(tc.id, r.Code, detail.House.Address)
			}
			if tc.candidate != "" && strings.Contains(detail.House.Photo.VisualScope, strings.TrimPrefix(tc.candidate, "Мытищи, ")) {
				t.Fatal("alternate address leaked in photo scope", tc.id)
			}

		}
		for _, mode := range []string{"expanded", "balanced", "strict", "expanded"} {
			path := "/v1/building-research/" + tc.id + "?city=msk&accuracy=" + mode
			a := readAPIResponse[citymap.UnifiedDetail](t, sessionRequest(app, "GET", path, owner), 200)
			g := readAPIResponse[publicUnifiedDTO](t, sessionRequest(app, "GET", path, guest), 200)
			year, candidate := tc.year, tc.candidate
			if mode == "strict" {
				year = ""
			}
			if mode != "expanded" {
				candidate = ""
			}
			for key, want := range map[string]string{"years": year, "address_candidate": candidate} {
				own, pub := a.BuildingFacts[key], g.BuildingFacts[key]
				if own.Value != want || pub.Value != want {
					t.Fatal(tc.id, mode, key, own, pub)
				}
				if want != "" {
					precision := tc.precision
					if key == "address_candidate" {
						precision = "source_building_address_candidate"
					}
					if len(pub.Sources) != 1 || pub.Confidence != "source_reported" || pub.Sources[0].Precision != precision || pub.Sources[0].Evidence != "mytishchi_supplemental_review" || pub.Sources[0].Source.URL != tc.sourceURL || pub.Sources[0].Verified == nil || *pub.Sources[0].Verified {
						t.Fatal(tc.id, mode, key, pub)
					}
				} else if key == "address_candidate" && tc.candidate != "" && !containsPublicKey(g.FilteredFields, key) {
					t.Fatal("missing candidate visibility guard", tc.id, mode)
				}
			}
			if g.SearchAvailable || g.FreeSearchAvailable || g.EntryAvailable || g.Reason != "public_read_only" || containsPublicKey(a.FoundFields, "address_candidate") || containsPublicKey(a.MissingFields, "address_candidate") || containsPublicKey(a.MissingFields, "years") != (year == "") {
				t.Fatal(tc.id, mode, "search semantics changed", a.MissingFields)
			}
		}
	}

	// Two reviewed completion years, two commissioning-year estimates,
	// one probable estimate candidate on the exact real pack, both roles.
	for _, tc := range []struct {
		id, field, precision string
		probable             bool
		count                int
	}{
		{"msk-osm-way-1378186969", "years", "source_building_year", false, 3},
		{"msk-osm-relation-19989687", "years", "source_building_year", false, 3},
		{"msk-osm-way-1381515672", "year_candidate", "source_year_candidate", true, 2},
		{"msk-osm-way-1553590458", "years", "approximate", false, 1},
		{"msk-osm-way-1553592098", "years", "approximate", false, 1},
	} {
		for _, mode := range []string{"balanced", "expanded", "strict", "expanded"} {
			path := "/v1/building-research/" + tc.id + "?city=msk&accuracy=" + mode
			a := readAPIResponse[citymap.UnifiedDetail](t, sessionRequest(app, "GET", path, owner), 200)
			g := readAPIResponse[publicUnifiedDTO](t, sessionRequest(app, "GET", path, guest), 200)
			want := "2025"
			if mode == "strict" || mode == "balanced" && tc.probable {
				want = ""
			}
			own, pub := a.BuildingFacts[tc.field], g.BuildingFacts[tc.field]
			if own.Value != want || pub.Value != want || g.SearchAvailable || g.FreeSearchAvailable || g.EntryAvailable || g.Reason != "public_read_only" {
				t.Fatal(tc.id, mode, own, pub, g)
			}
			if want != "" {
				if own.Confidence != "source_reported" || pub.Confidence != "source_reported" || len(pub.Sources) != tc.count || len(own.Sources) != tc.count {
					t.Fatal(tc.id, mode, own, pub)
				}
				for i, src := range pub.Sources {
					if src.Source.URL != own.Sources[i].Source.URL || src.Source.Title != own.Sources[i].Source.Title || src.Evidence != "mytishchi_official_review" || src.Verified == nil || *src.Verified {
						t.Fatal(tc.id, src, own.Sources[i])
					}
					if src.Precision != tc.precision || tc.precision != "source_building_year" && !strings.Contains(src.Source.Title, "Год ввода в эксплуатацию, принят за оценку года постройки") {
						t.Fatal("commissioning estimate precision or explanation", src)
					}
				}
			} else if own.Confidence != "unknown" || pub.Confidence != "unknown" || !containsPublicKey(g.FilteredFields, tc.field) || len(pub.Sources) != 0 {
				t.Fatal("hidden field leaked", tc.id, mode, own, pub, g.FilteredFields)
			}
			for _, fields := range [][]string{a.MissingFields, a.FoundFields, g.MissingFields, g.FoundFields} {
				if containsPublicKey(fields, "year_candidate") {
					t.Fatal("candidate was a target", tc.id, fields)
				}
			}
			if containsPublicKey(a.MissingFields, "years") != (tc.field != "years" || mode == "strict") {
				t.Fatal("year targeting changed", tc.id, mode, a.MissingFields)
			}
		}
	}

	for _, id := range []string{"msk-osm-way-137207963", "msk-osm-way-371905930", "msk-osm-way-49696071", "msk-osm-way-643163581",
		"msk-osm-relation-12511483",
		"msk-osm-relation-12511705",
		"msk-osm-relation-17547554",
		"msk-osm-relation-17779173",
		"msk-osm-relation-17870032",
		"msk-osm-relation-3277226",
		"msk-osm-way-127161468",
		"msk-osm-way-127293015",
		"msk-osm-way-127601982",
		"msk-osm-way-1297193097",
		"msk-osm-way-1424757398",
		"msk-osm-way-143812937",
		"msk-osm-way-143812949",
		"msk-osm-way-1555328948",
		"msk-osm-way-219532152",
		"msk-osm-way-321773382",
		"msk-osm-way-332170705",
		"msk-osm-way-35603781",
		"msk-osm-way-35603786",
		"msk-osm-way-35603905",
		"msk-osm-way-356269872",
		"msk-osm-way-37516938",
		"msk-osm-way-395004956",
		"msk-osm-way-41749464",
		"msk-osm-way-442785977",
		"msk-osm-way-492677356",
		"msk-osm-way-49776109",
		"msk-osm-way-49776163",
		"msk-osm-way-50291680",
		"msk-osm-way-50293776",
		"msk-osm-way-50312436",
		"msk-osm-way-50323109",
		"msk-osm-way-50345093",
		"msk-osm-way-50554096",
		"msk-osm-way-50554180",
		"msk-osm-way-50554217",
		"msk-osm-way-50726928",
		"msk-osm-way-50906038",
		"msk-osm-way-51272904",
		"msk-osm-way-51273008",
		"msk-osm-way-51273010",
		"msk-osm-way-51274056",
		"msk-osm-way-51274057",
		"msk-osm-way-52060275",
		"msk-osm-way-56751812",
		"msk-osm-way-56751814",
		"msk-osm-way-61599498",
		"msk-osm-way-690164321",
		"msk-osm-way-72488302",
		"msk-osm-way-72488306",
		"msk-osm-way-767953349",
		"msk-osm-way-83270814",
		"msk-osm-way-86094090",
		"msk-osm-way-86094092",
		"msk-osm-way-91500312",
		"msk-osm-way-91742483",
		"msk-osm-way-91742617",
		"msk-osm-way-91742664",
		"msk-osm-way-91742803",
		"msk-osm-way-91742849",
		"msk-osm-way-91745233",
		"msk-osm-way-925878655",
		"msk-osm-way-995878022",
	} {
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
			if strings.HasPrefix(photo.Page, "https://domophoto.ru/photo/") || strings.HasPrefix(photo.Page, "https://xn--d1aqfbaa1ao.xn--p1ai/photo/") {
				if photo.License != "CC BY-SA 4.0" || photo.LicenseURL != "https://creativecommons.org/licenses/by-sa/4.0/" {
					t.Fatal("UI photo contract license", id, photo.License, photo.LicenseURL)
				}
			}
			// Exact actual HTTP JSON for UI contract review (visible only
			// with go test -v); no live request or fixture substitution.
			if id == "msk-osm-way-1424757398" || id == "msk-osm-way-1555328948" || id == "msk-osm-way-127293015" || id == "msk-osm-way-395004956" || id == "msk-osm-way-37516938" || id == "msk-osm-way-41749464" {
				role := "owner"
				if token == guest {
					role = "guest"
				}
				t.Logf("PHOTO_CONTRACT %s %s %s", id, role, r.Body.String())
			}
			if photo.VisualScope == "" || (photo.CaptureDate == "" && !strings.Contains(photo.VisualScope, "дата съёмки неизвестна")) || photo.CurrentAppearanceVerified == nil || *photo.CurrentAppearanceVerified || photo.LicenseURL == "" || photo.Author == "" || !(strings.HasPrefix(photo.Page, "https://commons.wikimedia.org/wiki/File:") || strings.HasPrefix(photo.Page, "https://domophoto.ru/photo/") || strings.HasPrefix(photo.Page, "https://xn--d1aqfbaa1ao.xn--p1ai/photo/")) {
				t.Fatal(photo)
			}
			if (id == "msk-osm-way-643163581" || id == "msk-osm-way-1424757398") && !strings.Contains(photo.VisualScope, "строительства") {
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
