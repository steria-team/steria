package pictures

import (
	"context"
	"github.com/steria-team/steria/internal/citymap"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestMoscowCorpusExactNormalization(t *testing.T) {
	target, ok := parseMoscowAddress("Тверская улица, 8 корпус 1")
	if !ok {
		t.Fatal("target invalid")
	}
	for _, s := range []string{"Тверская улица 8к1", "улица Тверская, 8 корп. 1", "Тверская улица 8 к.1", "Tverskaya Street 8k1", "Tverskaya Street 8 k 1", "Тверская улица 8к 1"} {
		x, ok := parseMoscowAddress(s)
		if !ok || x != target {
			t.Fatal(s, x, ok, target)
		}
	}
	for _, s := range []string{"Тверская улица 8", "Тверская улица 8к2", "Тверская улица 8с1", "Тверская улица 8 строение 1", "Tverskaya Street 8k11", "Тверская улица 8а к1", "Тверская улица 8/1", "Тверская площадь 8к1", "Тверская улица 8к1/8к2", "Тверская улица 8к1 корпус 2", "Tverskaya Street 18 k1", "Tverskaya Lane 8k1"} {
		if _, ok := matchMoscowAddress(target, s); ok {
			t.Fatal("false match", s)
		}
	}
	base, ok := parseMoscowAddress("Тверская улица 8")
	if !ok {
		t.Fatal(base)
	}
	for _, s := range []string{"Тверская улица 8к1", "Тверская улица 8 к1", "Тверская улица 8 корпус 1", "Тверская улица 8с1", "Тверская улица 8 с.1", "Тверская улица 8к11", "Тверская улица 8б", "Тверская улица 8/1"} {
		if _, ok = matchMoscowAddress(base, s); ok {
			t.Fatal("base matched", s)
		}
	}
	if got := target.reviewedEnglishQuery(); got != "Tverskaya Street 8 k1" {
		t.Fatal(got)
	}
}
func TestMoscowAddressOnlyReviewedAliasQueryAndExterior(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "улица Каховка, 14 к1", Lat: 9.5, Lon: 100}
	good := managedCandidate("Moscow Kakhovka Street 14 k1 facade 2025-03 599", "Kakhovka Street 14 k1 exterior")
	var calls []url.Values
	p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{nil, nil, {good}}, &calls))
	if p == nil || e != nil || len(calls) != 3 || calls[2].Get("gsrsearch") != `"Kakhovka Street 14 k1" Moscow` {
		t.Fatal(p, e, calls)
	}
	// The actual returned rows #594/#599 only contain address, no exterior
	// cue; camera is far from building center. No new golden success.
	actual := managedCandidate("Moscow Kakhovka Street 14 k1 2025-03 599", "Kakhovka Street 14 k1")
	actual.Coordinates[0].Lat = req.Lat + 0.0012
	target, _ := parseMoscowAddress(req.Address)
	if _, ok := matchMoscowAddress(target, actual.Title); !ok {
		t.Fatal("recorded metadata address missed")
	}
	if mskAddressExteriorIdentity(target, actual) {
		t.Fatal("ambiguous recorded streetscape promoted")
	}
	for _, c := range []commonsPage{
		actual,
		managedCandidate("Kakhovka Street 14 k1 14 k2 facade", "Kakhovka Street 14 k1 exterior"),
		managedCandidate("Kakhovka Street 14 k1 facade", "Kakhovka Street 14 k1 four towers exterior"),
		managedCandidate("Kakhovka Street 14 k1 facade", "Kakhovka Street 14 k2 exterior"),
		managedCandidate("Kakhovka Street 14 k2 facade", "Kakhovka Street 14 k1 exterior"),
		managedCandidate("Kakhovka Street 14 s1 facade", "Kakhovka Street 14 k1 exterior"),
		managedCandidate("Kakhovka Street 14 k1 facade", "Kakhovka Street 14 k1 and Kakhovka Street 14 k2 exterior"),
	} {
		var calls []url.Values
		if p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{c}, {c}, {c}}, &calls)); p != nil || e != nil || len(calls) != 3 {
			t.Fatal(c.Title, p, e, calls)
		}
	}
	good.Coordinates[0].Lat += 0.0012
	calls = nil
	if p, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{good}, {good}, {good}}, &calls)); p != nil || e != nil {
		t.Fatal("far camera accepted", p, e)
	}
}
func TestMoscowMultiTowerNegativeAndBYSA(t *testing.T) {
	// Even a numbered Zelenograd corpus does not prove a photograph of four towers.
	if moscowExteriorAndSingleSubject("zelenograd 1801 1804 four towers exterior") {
		t.Fatal("multi tower admitted")
	}
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "Тверская улица, 8 корпус 1", Lat: 9.5, Lon: 100}
	p := managedCandidate("Tverskaya Street 8k1 facade", "Tverskaya Street 8k1 exterior")
	p.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "CC BY-SA 4.0"}
	p.ImageInfo[0].ExtMetadata["LicenseUrl"] = commonsMeta{Value: "https://creativecommons.org/licenses/by-sa/4.0"}
	var calls []url.Values
	if got, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{p}, {p}, {p}}, &calls)); got == nil || got.Usage != "display_only" || e != nil {
		t.Fatal(got, e)
	}
}

func TestMskHistoricalCandidatePriorityAndStopOnBusy(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "улица Каховка, 14 к1", Lat: 9.5, Lon: 100, PhotoCandidateTitle: "File:Historical pointer.jpg"}
	var calls []url.Values
	// A historical pointer can be wrong, even if the source polygon matched.
	wrong := managedCandidate("Historical pointer", "Other building facade")
	got, e := findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{wrong}, nil, nil}, &calls))
	if got != nil || e != nil || len(calls) != 3 || calls[0].Get("titles") != req.PhotoCandidateTitle || calls[1].Get("generator") != "geosearch" || calls[2].Get("generator") != "search" {
		t.Fatal(got, e, calls)
	}
	// Exact title and full current verifier must pass, not just filename.
	req.PhotoCandidateTitle = "File:Kakhovka Street 14 k1 facade.jpg"
	good := managedCandidate("Kakhovka Street 14 k1 facade", "Kakhovka Street 14 k1 exterior")
	good.Title = req.PhotoCandidateTitle
	calls = nil
	got, e = findCommonsBuildingPhoto(context.Background(), req, commonsMock(t, [][]commonsPage{{good}}, &calls))
	if got == nil || e != nil || len(calls) != 1 {
		t.Fatal(got, e, calls)
	}
	// Provider maxlag is never a reason to fire another query.
	n := 0
	client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		n++
		return &http.Response{StatusCode: 200, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"code":"maxlag"}}`)), Request: r}, nil
	})}
	if got, e = findCommonsBuildingPhoto(context.Background(), req, client); got != nil || e == nil || n != 1 {
		t.Fatal(got, e, n)
	}
}
