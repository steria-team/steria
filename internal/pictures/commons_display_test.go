package pictures

import (
	"context"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestDisplayOnlyPhotoPrefersDerivativeAndNeverDraws(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Name: "Example Museum", Lat: 9.5, Lon: 100}
	display := managedCandidate("Example Museum facade", "Example Museum exterior")
	display.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "CC BY-SA 4.0"}
	display.ImageInfo[0].ExtMetadata["LicenseUrl"] = commonsMeta{Value: "https://creativecommons.org/licenses/by-sa/4.0"}
	good := managedCandidate("Example Museum exterior", "Example Museum exterior")
	var calls []url.Values
	p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{display}, {good}}, &calls))
	if p == nil || e != nil || p.Usage != "" || p.License != "CC BY 4.0" || len(calls) != 2 {
		t.Fatal(p, e, calls)
	}
	calls = nil
	p, e = findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{display}, nil}, &calls))
	if p == nil || e != nil || p.Usage != "display_only" || p.License != "CC BY-SA 4.0" {
		t.Fatal(p, e)
	}
	h := houses.House{CityID: "msk", FeatureID: "example", Photo: &houses.Photo{Usage: houses.PhotoDisplayOnly, License: p.License, Source: p.Source, Page: p.Page}}
	studio := &fakeStudio{}
	s, e := NewService(t.TempDir(), Cities["spb"], studio, 5)
	if e != nil {
		t.Fatal(e)
	}
	for _, start := range []func(houses.House, string, bool) (Picture, error){s.Start, s.StartPair, s.StartBeta} {
		got, e := start(h, "owner", true)
		if e != nil || got.Status != Unknown {
			t.Fatal(got, e)
		}
	}
	if s.started != 0 || len(studio.calls) != 0 {
		t.Fatal("paid generation", s.started, studio.calls)
	}
	if drawn, e := s.draw(context.Background(), &job{Studio: studio}, h.ID(), h, nil); drawn || e != nil || len(studio.calls) != 0 {
		t.Fatal(drawn, e, studio.calls)
	}
	for _, f := range []func(context.Context, *job, photoLoader, City, houses.House, func(Stage)) (Facts, error){look, lookBeta} {
		_, e := f(context.Background(), &job{Studio: studio}, func(context.Context, WebPhoto) ([]byte, error) { t.Fatal("loaded display-only photo"); return nil, nil }, Cities["msk"], h, func(Stage) {})
		if e != nil || len(studio.calls) != 0 {
			t.Fatal(e, studio.calls)
		}
	}
	// Missing usage in a newly checked BY-SA record is still blocked.
	h.Photo.Usage = ""
	h.Photo.CheckedAt = "2026-12-30T00:00:00Z"
	if h.CanGenerateIllustration() {
		t.Fatal("checked BY-SA eligible")
	}
	// Historical embedded SPB photo behavior is unchanged pending migration.
	h.CityID = "spb"
	h.Photo.CheckedAt = ""
	if !h.CanGenerateIllustration() {
		t.Fatal("legacy behavior changed")
	}
}

func TestYandexDiscoveryOnlyCommonsTitlesAndMetadataBudget(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", ExplicitPhoto: true, AllowYandexPhotoDiscovery: true, Name: "Example Museum", Lat: 9.5, Lon: 100}
	candidate := managedCandidate("Example Museum facade", "Example Museum exterior")
	paid := 0
	discover := func(_ context.Context, q string) ([]WebPhoto, error) {
		paid++
		if !strings.Contains(q, "site:commons.wikimedia.org") {
			t.Fatal(q)
		}
		return []WebPhoto{
			{Image: "https://evil.example/private.jpg", Thumbnail: "https://evil.example/preview.jpg", Page: "https://evil.example/page"},
			{Image: "https://commons.wikimedia.org/wiki/File:Wrong.jpg", Page: "https://www.booking.com/page"},
			{Image: "https://evil.example/no.jpg", Page: candidate.ImageInfo[0].DescriptionURL},
			{Page: "https://commons.wikimedia.org/wiki/File:Other.jpg?secret=1"},
		}, nil
	}
	var calls []url.Values
	got, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{nil, nil, {candidate}}, &calls), discover)
	if got == nil || e != nil || paid != 1 || len(calls) != 3 || calls[2].Get("titles") != "File:Example Museum facade.jpg" {
		t.Fatal(got, e, paid, calls)
	}
	req.YandexPhotoSkipFree = true
	calls = nil
	paid = 0
	got, e = findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{candidate}}, &calls), discover)
	if got == nil || e != nil || paid != 1 || len(calls) != 1 || calls[0].Get("titles") != "File:Example Museum facade.jpg" {
		t.Fatal("repeated free discovery", got, e, paid, calls)
	}
	req.YandexPhotoSkipFree = false
	req.AllowYandexPhotoDiscovery = false
	calls = nil
	paid = 0
	got, e = findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{nil, nil}, &calls), discover)
	if got != nil || e != nil || paid != 0 || len(calls) != 2 {
		t.Fatal(got, e, paid, calls)
	}
	req.AllowYandexPhotoDiscovery = true
	for _, raw := range []string{"https://commons.wikimedia.org.evil.test/wiki/File:X.jpg", "http://commons.wikimedia.org/wiki/File:X.jpg", "https://commons.wikimedia.org/wiki/Special:FilePath/X.jpg", "https://commons.wikimedia.org/wiki/File:X.jpg#x", "https://commons.wikimedia.org/wiki/File:X%2FY.jpg", "https://commons.wikimedia.org/wiki/File:X.jpg|File:Y.jpg"} {
		if yandexCommonsFileTitle(raw) != "" {
			t.Fatal(raw)
		}
	}
	// Provider busy in free phase: never spend Yandex or continue.
	paid = 0
	n := 0
	client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		n++
		return &http.Response{StatusCode: 429, Body: http.NoBody, Header: make(http.Header)}, nil
	})}
	got, e = findCommonsBuildingPhoto(context.Background(), req, client, discover)
	if got != nil || e == nil || n != 1 || paid != 0 {
		t.Fatal(got, e, n, paid)
	}
}
