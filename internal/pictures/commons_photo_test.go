package pictures

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/steria-team/steria/internal/citymap"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestCommonsMetadataLookup(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Lat: 9.5, Lon: 100, Name: "Fixture Hotel"}
	for _, tc := range []struct {
		name, body string
		status     int
		wantErr    bool
	}{
		{"no match", `{"query":{"pages":[]}}`, 200, false},
		{"null error", `{"error":null,"query":{}}`, 200, false},
		{"service error", `{"error":{"code":"maxlag"}}`, 200, true},
		{"incomplete response", `{"query":`, 200, true},
		{"rate limited", "", 429, true},
		{"connection failed", "", 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
				calls++
				q := r.URL.Query()
				if r.URL.Hostname() != "commons.wikimedia.org" || r.Method != "GET" || q.Get("ggscoord") != "9.500000|100.000000" || q.Get("generator") != "geosearch" || q.Get("ggslimit") != "12" {
					t.Fatalf("unexpected lookup %s %s", r.Method, r.URL)
				}
				if tc.status == 0 {
					return nil, errors.New("offline")
				}
				return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(tc.body)), Header: make(http.Header)}, nil
			})}
			got, err := findCommonsPhoto(t.Context(), req, client)
			if calls != 1 || got != nil || (err != nil) != tc.wantErr {
				t.Fatalf("calls=%d photo=%v err=%v", calls, got, err)
			}
			if photo, err := findCommonsPhoto(t.Context(), citymap.ResearchRequest{City: "spb"}, client); photo != nil || err != nil || calls != 1 {
				t.Fatal("unexpected out-of-city lookup")
			}
		})
	}
}

func TestCommonsPhotoRequiresProximityAndIdentity(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Example Hotel", Address: "25 Shore Road", Lat: 9.5, Lon: 100}
	candidate := func() commonsPage {
		return commonsPage{Title: "File:Example Hotel facade.jpg", Coordinates: []commonsCoord{{Lat: 9.5, Lon: 100}}, ImageInfo: []commonsImage{{ThumbURL: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/Test.jpg/960px-Test.jpg", DescriptionURL: "https://commons.wikimedia.org/wiki/File:Test.jpg", MIME: "image/jpeg", MediaType: "BITMAP", Width: 960, Height: 500, ExtMetadata: map[string]commonsMeta{"Artist": {Value: "<a>Public Photographer</a>"}, "LicenseShortName": {Value: "CC BY 4.0"}, "LicenseUrl": {Value: "https://creativecommons.org/licenses/by/4.0/"}, "ImageDescription": {Value: "Example Hotel, 25 Shore Road, facade"}}}}}
	}
	good := candidate()
	if p := chooseCommonsPhoto(req, []commonsPage{good}); p == nil || p.Author != "Public Photographer" || p.License != "CC BY 4.0" {
		t.Fatal(p)
	}
	for _, mutate := range []func(*commonsPage){
		func(p *commonsPage) { p.Coordinates[0].Lat = 9.51 },
		func(p *commonsPage) {
			p.Title = "File:Different Hotel.jpg"
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Different Hotel 25 Shore Road"}
		},
		func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Example Hotel 26 Shore Road"}
		},
		func(p *commonsPage) { p.ImageInfo[0].ThumbURL = "https://booking.com/private.jpg" },
	} {
		p := candidate()
		mutate(&p)
		if got := chooseCommonsPhoto(req, []commonsPage{p}); got != nil {
			t.Fatal(got)
		}
	}
}

// The app is private, so rights never exclude a photo of the right building.
func TestCommonsPhotoRightsAreOnlyRecorded(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Name: "Example Museum", Lat: 9.5, Lon: 100}
	for license, link := range map[string]string{"CC BY-SA 3.0": "http://creativecommons.org/licenses/by-sa/3.0/", "GFDL": "https://www.gnu.org/copyleft/fdl.html", "": ""} {
		p := managedCandidate("Example Museum facade", "Example Museum exterior")
		meta := p.ImageInfo[0].ExtMetadata
		meta["LicenseShortName"], meta["LicenseUrl"] = commonsMeta{Value: license}, commonsMeta{Value: link}
		meta["Restrictions"] = commonsMeta{Value: "trademarked"}
		delete(meta, "Artist")
		var calls []url.Values
		got, err := findCommonsBuildingPhoto(t.Context(), req, commonsMock(t, [][]commonsPage{{p}}, &calls))
		if err != nil || got == nil || got.Author != "Автор не указан" || len(calls) != 1 {
			t.Fatal(license, got, err)
		}
		if license == "CC BY-SA 3.0" && got.LicenseURL != "https://creativecommons.org/licenses/by-sa/3.0/" || license != "CC BY-SA 3.0" && got.LicenseURL != "" {
			t.Fatal(got.LicenseURL)
		}
	}
}

type commonsTransport func(*http.Request) (*http.Response, error)

func (f commonsTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func managedCandidate(name, description string) commonsPage {
	filename := strings.ReplaceAll(name, " ", "_") + ".jpg"
	escaped := url.PathEscape(filename)
	return commonsPage{Title: "File:" + filename, Coordinates: []commonsCoord{{Lat: 9.5, Lon: 100}}, ImageInfo: []commonsImage{{
		ThumbURL:       "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/" + escaped + "/960px-" + escaped,
		DescriptionURL: "https://commons.wikimedia.org/wiki/File:" + escaped,
		MIME:           "image/jpeg", MediaType: "BITMAP", Width: 960, Height: 500,
		ExtMetadata: map[string]commonsMeta{"Artist": {Value: "Photographer"}, "LicenseShortName": {Value: "CC BY 4.0"}, "LicenseUrl": {Value: "https://creativecommons.org/licenses/by/4.0/"}, "ImageDescription": {Value: description}},
	}}}
}
func commonsMock(t *testing.T, responses [][]commonsPage, queries *[]url.Values) *http.Client {
	t.Helper()
	return &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" || r.URL.Scheme != "https" || r.URL.Host != "commons.wikimedia.org" || r.URL.Path != "/w/api.php" || r.Header.Get("User-Agent") == "" {
			t.Fatalf("unexpected request %s", r.URL)
		}
		i := len(*queries)
		*queries = append(*queries, r.URL.Query())
		if i >= len(responses) {
			t.Fatal("too many requests")
		}
		pages := responses[i]
		if pages == nil {
			pages = []commonsPage{}
		}
		b, _ := json.Marshal(map[string]any{"query": map[string]any{"pages": pages}})
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(string(b))), Request: r}, nil
	})}
}

func TestCommonsManagedNamedFallback(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Example Hotel", Address: "25 Shore Road", Lat: 9.5, Lon: 100}
	wrong := managedCandidate("Example Hotel annex facade", "Example Hotel annex 25 Shore Road")
	good := managedCandidate("Example Hotel facade", "Example Hotel 25 Shore Road exterior")
	var calls []url.Values
	client := commonsMock(t, [][]commonsPage{{wrong}, {good}}, &calls)
	p, err := findCommonsPhotoManaged(context.Background(), req, client, CommonsPhotoHints{})
	if err != nil || p == nil || p.Page != good.ImageInfo[0].DescriptionURL || len(calls) != 2 {
		t.Fatalf("got %v %v, queries %v", p, err, calls)
	}
	if calls[0].Get("generator") != "geosearch" || calls[0].Get("ggsradius") != "100" || calls[0].Get("ggslimit") != "8" ||
		calls[1].Get("generator") != "search" || calls[1].Get("gsrsearch") != `"example hotel" Samui` || calls[1].Get("gsrnamespace") != "6" || calls[1].Get("gsrlimit") != "4" {
		t.Fatal(calls)
	}
}

func TestCommonsManagedRejectsUnsafeMatches(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Example Hotel", Address: "25 Shore Road", Lat: 9.5, Lon: 100}
	for _, tc := range []struct {
		name   string
		mutate func(*commonsPage)
	}{
		{"nearby", func(p *commonsPage) {
			*p = managedCandidate("Cafe near Example Hotel facade", "Cafe near Example Hotel 25 Shore Road exterior")
		}},
		{"similar name", func(p *commonsPage) {
			*p = managedCandidate("Other Example Hotel facade", "Other Example Hotel 25 Shore Road exterior")
		}},
		{"campus building", func(p *commonsPage) {
			*p = managedCandidate("Example Hotel villa facade", "Example Hotel villa 25 Shore Road exterior")
		}},
		{"pool", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Example Hotel 25 Shore Road pool near exterior"}
		}},
		{"no exterior", func(p *commonsPage) { *p = managedCandidate("Example Hotel", "Example Hotel 25 Shore Road") }},
		{"wrong address", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Example Hotel 125 Shore Road exterior"}
		}},
		{"no coordinates", func(p *commonsPage) { p.Coordinates = nil }},
		{"far coordinates", func(p *commonsPage) { p.Coordinates[0].Lat = 9.501 }},
		{"conflicting coordinates", func(p *commonsPage) { p.Coordinates = append(p.Coordinates, commonsCoord{Lat: 9.51, Lon: 100}) }},
		{"other file", func(p *commonsPage) {
			p.ImageInfo[0].DescriptionURL = "https://commons.wikimedia.org/wiki/File:Different.jpg"
		}},
		{"other thumb", func(p *commonsPage) {
			p.ImageInfo[0].ThumbURL = "https://upload.wikimedia.org/wikipedia/commons/thumb/a/a1/Different.jpg/960px-Different.jpg"
		}},
		{"restricted site", func(p *commonsPage) { p.ImageInfo[0].ThumbURL = "https://booking.com/hotel.jpg" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := managedCandidate("Example Hotel facade", "Example Hotel 25 Shore Road exterior")
			tc.mutate(&p)
			var calls []url.Values
			client := commonsMock(t, [][]commonsPage{{p}, {p}}, &calls)
			got, err := findCommonsPhotoManaged(context.Background(), req, client, CommonsPhotoHints{})
			if got != nil || err != nil || len(calls) != 2 {
				t.Fatal(got, err, calls)
			}
		})
	}
	// An OSM site-level identity is deliberately not an exact building.
	var calls []url.Values
	if p, err := findCommonsPhotoManaged(context.Background(), req, commonsMock(t, nil, &calls), CommonsPhotoHints{Scope: "site", Aliases: []string{"Example Hotel"}}); p != nil || err != nil || len(calls) != 0 {
		t.Fatal(p, err, calls)
	}
}
func TestCommonsManagedTrustedAlternatives(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Example Hotel", Address: "25 Shore Road", Lat: 9.5, Lon: 100}
	good := managedCandidate("โรงแรมตัวอย่าง ด้านหน้า", "โรงแรมตัวอย่าง 25 Shore Road ด้านหน้า")
	for _, tc := range []struct {
		name                 string
		hints                CommonsPhotoHints
		queryKey, queryValue string
		page                 commonsPage
	}{
		{"verified alias", CommonsPhotoHints{Scope: "building", Aliases: []string{"โรงแรมตัวอย่าง"}}, "gsrsearch", `"โรงแรมตัวอย่าง" เกาะสมุย`, good},
		{"exact depicts", CommonsPhotoHints{Scope: "building", WikidataID: "Q1234"}, "gsrsearch", "haswbstatement:P180=Q1234", managedCandidate("Example Hotel facade", "Example Hotel 25 Shore Road exterior")},
		{"exact P18", CommonsPhotoHints{Scope: "building", WikidataID: "Q1234", WikidataImage: "Example Hotel facade.jpg"}, "titles", "File:Example Hotel facade.jpg", managedCandidate("Example Hotel facade", "Example Hotel 25 Shore Road exterior")},
		{"exact category", CommonsPhotoHints{Scope: "building", Category: "Example Hotel"}, "gsrsearch", `incategory:"Example Hotel"`, managedCandidate("Example Hotel facade", "Example Hotel 25 Shore Road exterior")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls []url.Values
			p, err := findCommonsPhotoManaged(context.Background(), req, commonsMock(t, [][]commonsPage{nil, nil, {tc.page}}, &calls), tc.hints)
			if p == nil || err != nil || len(calls) != 3 || calls[2].Get(tc.queryKey) != tc.queryValue {
				t.Fatalf("got %v %v %v", p, err, calls)
			}
		})
	}
	// Even an exact trusted P18/depicts hint cannot replace file coordinates.
	var calls []url.Values
	noCoordinates := managedCandidate("Example Hotel facade", "Example Hotel 25 Shore Road exterior")
	noCoordinates.Coordinates = nil
	p, err := findCommonsPhotoManaged(context.Background(), req, commonsMock(t, [][]commonsPage{nil, nil, {noCoordinates}}, &calls), CommonsPhotoHints{Scope: "building", WikidataID: "Q1234", WikidataImage: "Example Hotel facade.jpg"})
	if p != nil || err != nil || len(calls) != 3 {
		t.Fatal(p, err, calls)
	}
	// A model-proposed alias or unverified ID is not trusted without scope.
	calls = nil
	p, err = findCommonsPhotoManaged(context.Background(), req, commonsMock(t, [][]commonsPage{nil, nil}, &calls), CommonsPhotoHints{Aliases: []string{"โรงแรมตัวอย่าง"}, WikidataID: "Q1234", WikidataImage: "Example Hotel facade.jpg"})
	if p != nil || err != nil || len(calls) != 2 {
		t.Fatal(p, err, calls)
	}
}
func TestCommonsManagedNoFallbackOnProviderError(t *testing.T) {
	req := citymap.ResearchRequest{City: "samui", Name: "Example Hotel", Lat: 9.5, Lon: 100}
	for _, code := range []int{429, 503, 200} {
		calls := 0
		client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: code, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"code":"maxlag"}}`)), Request: r}, nil
		})}
		if p, err := findCommonsPhotoManaged(context.Background(), req, client, CommonsPhotoHints{}); p != nil || err == nil || calls != 1 {
			t.Fatal(p, err, calls)
		}
	}
}

func TestExplicitCommonsBuildingCities(t *testing.T) {
	for _, tc := range []struct {
		city, name, address, alias, suffix string
	}{
		{"msk", "Манеж", "Манежная площадь, 1", "Moscow Manege", "Moscow"},
		{"bangkok", "อาคารไปรษณีย์กลาง", "Charoen Krung Road 1160", "Grand Postal Building", "Bangkok"},
		{"spb", "Зимний дворец", "Дворцовая площадь 2", "Winter Palace", "Saint Petersburg"},
	} {
		t.Run(tc.city, func(t *testing.T) {
			req := citymap.ResearchRequest{City: tc.city, Scope: "building", Name: tc.name, Address: tc.address, Lat: 9.5, Lon: 100,
				RetrievalIdentity: &citymap.RetrievalIdentity{Scope: "building", Aliases: []string{tc.alias}}}
			good := managedCandidate(tc.alias+" facade", tc.alias+" exterior "+tc.address)
			var calls []url.Values
			p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{nil, nil, {good}}, &calls))
			if p == nil || e != nil || len(calls) != 3 || !strings.HasSuffix(calls[1].Get("gsrsearch"), " "+tc.suffix) {
				t.Fatal(p, e, calls)
			}
			req.Scope = "site"
			calls = nil
			if p, e = findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, nil, &calls)); p != nil || e == nil || len(calls) != 0 {
				t.Fatal(p, e, calls)
			}
			req.Scope = "building"
			req.RetrievalIdentity.Scope = "site"
			calls = nil
			if p, e = findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, nil, &calls)); p != nil || e == nil || len(calls) != 0 {
				t.Fatal(p, e, calls)
			}
		})
	}
}
func TestExplicitCommonsAddressOnly(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "Манежная площадь, 1", Lat: 9.5, Lon: 100}
	good := managedCandidate("Манежная площадь 1 фасад", "Манежная площадь, 1 фасад")
	var calls []url.Values
	p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{nil, {good}}, &calls))
	if p == nil || e != nil || len(calls) != 2 {
		t.Fatal(p, e, calls)
	}
	for _, tc := range []struct {
		name   string
		mutate func(*commonsPage)
	}{
		{"different number", func(p *commonsPage) {
			*p = managedCandidate("Манежная площадь 11 фасад", "Манежная площадь 11 фасад")
		}},
		{"fraction", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Манежная площадь 1/2 фасад"}
		}},
		{"corps", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Манежная площадь 1 корпус 2 фасад"}
		}},
		{"number suffix", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Манежная площадь 1а фасад"}
		}},
		{"nearby", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Рядом Манежная площадь 1 фасад"}
		}},
		{"far footprint", func(p *commonsPage) { p.Coordinates[0].Lat = 9.502 }},
		{"no coordinate", func(p *commonsPage) { p.Coordinates = nil }},
		{"other exterior", func(p *commonsPage) {
			*p = managedCandidate("Другой фасад", "Манежная площадь 1 фасад")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			candidate := managedCandidate("Манежная площадь 1 фасад", "Манежная площадь, 1 фасад")
			tc.mutate(&candidate)
			var calls []url.Values
			if p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{candidate}, {candidate}}, &calls)); p != nil || e != nil || len(calls) != 2 {
				t.Fatal(p, e, calls)
			}
		})
	}
	for _, address := range []string{"Манежная площадь", "Moo 3", "Koh Samui 84310", "Bangkok 10500", "корпус 1"} {
		req.Address = address
		calls = nil
		if p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, nil, &calls)); p != nil || e == nil || len(calls) != 0 {
			t.Fatal(p, e, calls)
		}
	}
}

func TestCommonsCurrentThumbnailMetadata(t *testing.T) {
	p := managedCandidate("Example Hotel facade", "Example Hotel exterior")
	p.ImageInfo[0].ThumbURL = strings.Replace(p.ImageInfo[0].ThumbURL, "upload.wikimedia.org", "thumb.wikimedia.org", 1) + "?utm_source=commons.wikimedia.org&utm_campaign=imageinfo&utm_content=thumbnail"
	p.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "CC0"}
	p.ImageInfo[0].ExtMetadata["LicenseUrl"] = commonsMeta{Value: "http://creativecommons.org/publicdomain/zero/1.0/deed.en"}
	req := citymap.ResearchRequest{City: "samui", Scope: "building", Name: "Example Hotel", Lat: 9.5, Lon: 100}
	var calls []url.Values
	got, err := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{p}}, &calls))
	if got == nil || err != nil || strings.Contains(got.Source, "?") || !strings.HasPrefix(got.Source, "https://thumb.wikimedia.org/") || got.LicenseURL != "https://creativecommons.org/publicdomain/zero/1.0/" {
		t.Fatal(got, err)
	}
	for _, u := range []string{
		p.ImageInfo[0].ThumbURL + "&other=1",
		strings.Replace(p.ImageInfo[0].ThumbURL, "thumb.wikimedia.org", "thumb.wikimedia.org.evil.test", 1),
		strings.Replace(p.ImageInfo[0].ThumbURL, "/wikipedia/commons/thumb/", "/wikipedia/commons/", 1),
		p.ImageInfo[0].ThumbURL + "#fragment",
	} {
		if normalizeCommonsThumb(u) != "" {
			t.Fatal(u)
		}
	}
}
