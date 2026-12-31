package pictures

import (
	"context"
	"github.com/steria-team/steria/internal/citymap"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// The first photo of the building is taken, whatever its licence is.
func TestShareAlikePhotoNeedsNoSubstitute(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Name: "Example Museum", Lat: 9.5, Lon: 100}
	first := managedCandidate("Example Museum facade", "Example Museum exterior")
	first.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "CC BY-SA 4.0"}
	first.ImageInfo[0].ExtMetadata["LicenseUrl"] = commonsMeta{Value: "https://creativecommons.org/licenses/by-sa/4.0"}
	second := managedCandidate("Example Museum exterior", "Example Museum exterior")
	var calls []url.Values
	p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{first}, {second}}, &calls))
	if p == nil || e != nil || p.Usage != "" || p.License != "CC BY-SA 4.0" || len(calls) != 1 {
		t.Fatal(p, e, calls)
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
