package pictures

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

// Minimal factual JSON-LD from the public official record, 31 Dec 2026;
// source https://um.mos.ru/houses/dom_beseduyushchikh_zmey/,
// full public HTML SHA-256 5c0cb83eda5d34dc570282dfae657374559609fab0970f8be0e029732ca5239b.
// The original article prose and image data are deliberately omitted.
// Source point independently lies inside exact frozen DEV rank 22 relation
// 2861679, geometry SHA 95ee5cc0dea84608831b87a205710e546278f6e62b668c74662429c6eab65442.
// CC BY 3.0, Узнай Москву (Правительство Москвы).
const umRank22URL = "https://um.mos.ru/houses/dom_beseduyushchikh_zmey/"
const umRank22Page = `<script type="application/ld+json">{"@context":"https://schema.org","@type":"LandmarksOrHistoricalBuildings","name":"Дом беседующих змей. Усадьба Латышевых — Бахрушиных — Бардыгиных","address":{"@type":"PostalAddress","streetAddress":"ЦАО, Воронцово Поле ул., дом 6-8, строение 1","addressLocality":"Москва","addressCountry":"Россия"},"geo":{"@type":"GeoCoordinates","latitude":55.75286622894,"longitude":37.649927232123},"additionalProperty":[{"@type":"PropertyValue","name":"Архитектурный стиль","value":"Эклектика"},{"@type":"PropertyValue","name":"Архитектурный стиль","value":"Модерн"},{"@type":"PropertyValue","name":"Годы постройки","value":"XIX-XX вв. "},{"@type":"PropertyValue","name":"Эпоха","value":"1910-е"}]}</script><footer>Creative Commons Attribution 3.0</footer>`

func umRank22Req() citymap.ResearchRequest {
	return citymap.ResearchRequest{City: "msk", Address: "улица Воронцово Поле, 6-8 с1", Scope: "building", UnifiedFields: []string{"architect", "style", "purpose", "original_purpose"}, UnifiedContainsPoint: func(lon, lat float64) bool { return lon == 37.649927232123 && lat == 55.75286622894 }}
}
func TestUnifiedUMRealExactRecordAndNoKnownDateOverwrite(t *testing.T) {
	req := umRank22Req()
	got := unifiedUMMoscowClaims(req, umRank22URL, umRank22Page)
	if len(got) != 1 || len(got["style"]) != 1 || got["style"][0].Value != "Эклектика; Модерн" || got["style"][0].Confidence != "ai_found" || got["style"][0].Source.License != "CC BY 3.0" || got["style"][0].Source.URL != umRank22URL || len(got["years"]) != 0 || len(got["architect"]) != 0 {
		t.Fatal(got)
	}
	// Only for a synthetic missing-year mask: preserve the broad literal
	// era; never replace the actual DEV22 known construction dates.
	req.UnifiedFields = []string{"years"}
	got = unifiedUMMoscowClaims(req, umRank22URL, umRank22Page)
	if len(got["years"]) != 1 || got["years"][0].Value != "XIX-XX вв." || got["years"][0].Precision != "source_qualified_period" {
		t.Fatal(got)
	}
	req = umRank22Req()
	for name, page := range map[string]string{
		"neighbor":                strings.Replace(umRank22Page, "строение 1", "строение 2", 1),
		"wrong city":              strings.Replace(umRank22Page, `"addressLocality":"Москва"`, `"addressLocality":"Тверь"`, 1),
		"complex":                 strings.Replace(umRank22Page, "Дом беседующих змей. Усадьба Латышевых — Бахрушиных — Бардыгиных", "Ансамбль зданий усадьбы", 1),
		"wrong point":             strings.Replace(umRank22Page, "37.649927232123", "37.649999999999", 1),
		"ambiguous second record": umRank22Page + umRank22Page,
		"duplicate key":           strings.Replace(umRank22Page, `"addressLocality":"Москва"`, `"addressLocality":"Тверь","addressLocality":"Москва"`, 1),
		"no current license":      strings.Replace(umRank22Page, "Creative Commons Attribution 3.0", "", 1),
		"blocked AI":              `<meta name="robots" content="noai">` + umRank22Page,
	} {
		t.Run(name, func(t *testing.T) {
			if c := unifiedUMMoscowClaims(req, umRank22URL, page); len(c) != 0 {
				t.Fatal(c)
			}
		})
	}
	req.UnifiedContainsPoint = nil
	if c := unifiedUMMoscowClaims(req, umRank22URL, umRank22Page); len(c) != 0 {
		t.Fatal("missing exact polygon proof", c)
	}
}

func TestUnifiedUMMixedComplexDateAndUnqualifiedArchitectNeverBecomeFacts(t *testing.T) {
	// Second real official JSON-LD sample, observed 31 Dec 2026.
	// Source exact address 8/2 стр1 did not uniquely resolve in live map;
	// previous Commons caption used 8 стр2; no guessed crosswalk.
	const u = "https://um.mos.ru/houses/dom-farfora/"
	const page = `<script type="application/ld+json">{"@context":"https://schema.org","@type":"LandmarksOrHistoricalBuildings","name":"Дом фарфора — Торговый дом М.С. Кузнецова","address":{"@type":"PostalAddress","streetAddress":"г. Москва, ул. Мясницкая, д. 8/2, стр. 1","addressLocality":"Москва","addressCountry":"Россия"},"geo":{"@type":"GeoCoordinates","latitude":55.760010302416,"longitude":37.631253692962},"additionalProperty":[{"@type":"PropertyValue","name":"Архитектурный стиль","value":"Модерн"},{"@type":"PropertyValue","name":"Архитектурный стиль","value":"Эклектика"},{"@type":"PropertyValue","name":"Годы постройки","value":"1899–1901 годы формирование комплекса — 1898–1903; последующие перестройки — 1910-е, 1920–1930-е годы"},{"@type":"PropertyValue","name":"Эпоха","value":"19 век, 1900-е, 1930-е"}]}</script><footer>Creative Commons Attribution 3.0</footer>`
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "Мясницкая улица, 8/2 с1", UnifiedFields: []string{"years", "style", "architect"}}
	if c := unifiedUMMoscowClaims(req, u, page); len(c) != 0 {
		t.Fatal("unresolved live address", c)
	}
	// Synthetic containment to exercise field parsing only, not a claim
	// that this source has been matched to a live building.
	req.UnifiedContainsPoint = func(lon, lat float64) bool { return lon == 37.631253692962 && lat == 55.760010302416 }
	got := unifiedUMMoscowClaims(req, u, page)
	if len(got) != 1 || got["style"][0].Value != "Модерн; Эклектика" || len(got["years"]) != 0 {
		t.Fatal(got)
	}
	mixed := strings.Replace(page, `"additionalProperty":[`, `"additionalProperty":[{"@type":"PropertyValue","name":"Архитекторы","value":"И. И. Иванов"},`, 1)
	if c := unifiedUMMoscowClaims(req, u, mixed); len(c["architect"]) != 0 {
		t.Fatal("unqualified phase architect", c)
	}
	req.Address = "Мясницкая улица, 8 с2"
	if c := unifiedUMMoscowClaims(req, u, page); len(c) != 0 {
		t.Fatal("different historical address", c)
	}
}

func TestUnifiedUMScopedPathAndRobots(t *testing.T) {
	for _, u := range []string{umRank22URL, "https://um.mos.ru/houses/dom-farfora/"} {
		p, e := url.Parse(u)
		if e != nil || !unifiedSourcePathAllowed(p) {
			t.Fatal(u, e)
		}
	}
	for _, u := range []string{"https://um.mos.ru/houses/", "https://um.mos.ru/places/dom/", "https://um.mos.ru/houses/dom/sub/", "https://um.mos.ru/houses/dom/?q=secret", "https://um.mos.ru/houses/dom/#a", "https://um.mos.ru/houses/dom%2Fsub/", "https://um.mos.ru/content/virtual_tours/"} {
		p, e := url.Parse(u)
		if e != nil || unifiedSourcePathAllowed(p) {
			t.Fatal(u, e)
		}
	}
	robots := "User-agent: *\nAllow: *\nDisallow: /content/virtual_tours/\nDisallow: /houses/private/\n"
	rule := unifiedRobotsForHost("um.mos.ru", robots)
	if !robotsAllows(rule, "/houses/dom-farfora/") || robotsAllows(rule, "/houses/private/") || robotsAllows(rule, "/content/virtual_tours/") || robotsAllows(unifiedRobotsForHost("other.example", robots), "/houses/dom/") {
		t.Fatal(rule)
	}
	if !unifiedRobotsContentDenied(robots + "Content-Signal: ai-input=no\n") {
		t.Fatal("AI policy denied must remain")
	}
}

func TestUnifiedUMOnlyRecordNoModelOrNeighborProse(t *testing.T) {
	req := umRank22Req()
	req.UnifiedFields = []string{"style"}
	fake := &unifiedFixtureSearch{docs: []webSearchResult{{URL: "https://um.mos.ru/places/neighbor/"}, {URL: umRank22URL}}}
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"um.mos.ru": true}, wait: func(context.Context) error { return nil }, read: func(_ context.Context, target string) (string, error) {
		if target != umRank22URL {
			t.Fatal("read outside exact catalogue", target)
		}
		return umRank22Page, nil
	}}
	got, err := r.unifiedBuilding(t.Context(), req, func(string) {})
	if err != nil || len(got.Claims) != 1 || fake.calls != 1 || fake.extract != 0 || len(got.UnifiedDiagnostics.Hosts) != 1 || got.UnifiedDiagnostics.Hosts[0].UnsafeURL != 1 {
		t.Fatal(got, err, fake.calls, fake.extract)
	}
	req.UnifiedFields = []string{"architect"}
	r.read = func(_ context.Context, _ string) (string, error) {
		return umRank22Page + "<article>Москва, улица Воронцово Поле, 6-8 с1. Архитектор здания: Другой человек.</article>", nil
	}
	got, err = r.unifiedBuilding(t.Context(), req, func(string) {})
	if err != nil || len(got.Claims) != 0 || fake.extract != 0 {
		t.Fatal("unqualified nearby prose", got, err)
	}
}

func TestUnifiedUMReaderPolicyNoScopeOrRedirectBypass(t *testing.T) {
	calls := 0
	redirect := false
	base := &http.Client{Transport: retrievalTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		if req.URL.Hostname() != "um.mos.ru" {
			t.Fatal("external host", req.URL)
		}
		h := make(http.Header)
		body := ""
		status := 200
		switch req.URL.Path {
		case "/robots.txt":
			h.Set("Content-Type", "text/plain")
			body = "User-agent: *\nAllow: *\nDisallow: /houses/private/\n"
		case "/houses/dom_beseduyushchikh_zmey/":
			h.Set("Content-Type", "text/html")
			body = umRank22Page
			if redirect {
				status = 308
				h.Set("Location", "/houses/other/")
			}
		default:
			t.Fatal("unexpected fetch", req.URL.Path)
		}
		return &http.Response{StatusCode: status, Header: h, Body: io.NopCloser(strings.NewReader(body)), Request: req}, nil
	})}
	r := &managedRetrieval{sourceHosts: map[string]bool{"um.mos.ru": true}, unifiedPolicy: true}
	if _, err := r.readAuthorized(t.Context(), "https://um.mos.ru/places/neighbor/", base); !errors.Is(err, errRetrievalNotAllowed) || calls != 0 {
		t.Fatal(err, calls)
	}
	if _, err := r.readAuthorized(t.Context(), "https://um.mos.ru/houses/private/", base); !errors.Is(err, errRetrievalPolicy) || calls != 1 {
		t.Fatal(err, calls)
	}
	calls = 0
	if body, err := r.readAuthorized(t.Context(), umRank22URL, base); err != nil || body != umRank22Page || calls != 2 {
		t.Fatal(err, calls)
	}
	calls = 0
	redirect = true
	if _, err := r.readAuthorized(t.Context(), umRank22URL, base); !errors.Is(err, errRetrievalUnavailable) || calls != 2 {
		t.Fatal("redirect followed or accepted", err, calls)
	}
}
