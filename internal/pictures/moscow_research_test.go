package pictures

import (
	"context"
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMoscowRussianSearchAPIContract(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		json.NewDecoder(r.Body).Decode(&body)
		q := body["query"].(map[string]any)
		if q["searchType"] != "SEARCH_TYPE_RU" || body["l10n"] != "LOCALIZATION_RU" || body["region"] != "213" || body["responseFormat"] != "FORMAT_XML" || !strings.Contains(q["queryText"].(string), "Москва") {
			t.Fatal(body)
		}
		json.NewEncoder(w).Encode(map[string]any{"rawData": []byte(`<yandexsearch><response><results><grouping><group><doc><url>https://ru.wikipedia.org/wiki/Пример</url></doc></group></grouping></results></response></yandexsearch>`)})
	}))
	defer srv.Close()
	y := NewYandex("folder", "dummy")
	y.searchURL = srv.URL
	y.client = srv.Client()
	out, e := y.SearchWebRussian(context.Background(), "Тверская улица 10 Москва")
	if e != nil || len(out) != 1 {
		t.Fatal(out, e)
	}
}
func TestMoscowExactSourceAndTemporalEvidence(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Name: "Example Building", Address: "Тверская улица 10", Scope: "building", Managed: true, Accuracy: "strict"}
	prefix := "Example Building, Тверская улица 10, Москва, "
	url := "https://ru.wikipedia.org/wiki/Пример"
	for _, tc := range []struct {
		field, value, excerpt string
		want                  bool
	}{
		{"years", "1900", prefix + "построено в 1900 году.", true},
		{"years", "1900", prefix + "открыто в 1900 году.", false},
		{"years", "1900", prefix + "реставрация завершена, построено в 1900 году.", false},
		{"years", "1900", "Example Building, Тверская улица 10 корпус 2, Москва, построено в 1900 году.", false},
		{"years", "1900", "Example Building, Тверская улица 100, Москва, построено в 1900 году.", false},
		{"years", "1900", "Example Building, Тверская улица 10, Тверь, построено в 1900 году.", false},
		{"purpose", "музей", prefix + "в настоящее время используется как музей.", true},
		{"original_purpose", "почта", prefix + "построено как почта.", true},
		{"purpose", "почта", prefix + "построено как почта.", false},
		{"original_purpose", "музей", prefix + "в настоящее время используется как музей.", false},
		{"architect", "Архитектор А", prefix + "построено по проекту Архитектор А.", true},
		{"style", "модерн", prefix + "архитектурный стиль: модерн.", true},
		{"style", "модерн", prefix + "филиал рядом, архитектурный стиль: модерн.", false},
	} {
		t.Run(tc.field+tc.excerpt, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: tc.field, Value: tc.value, URL: url, Excerpt: tc.excerpt}}})
			out, e := verifyMoscowFacts(req, string(raw), map[string]string{url: tc.excerpt})
			if e != nil || (len(out) > 0) != tc.want {
				t.Fatal(out, e)
			}
		})
	}
	qs := moscowQueries(req)
	if len(qs) != 2 || !strings.Contains(qs[0].Text, "Тверская") || !strings.Contains(qs[0].Text, "Москва") || !strings.Contains(qs[0].Text, "site:ru.wikipedia.org") {
		t.Fatal(qs)
	}
	req.Address = ""
	if len(moscowQueries(req)) != 0 {
		t.Fatal("anonymous query")
	}
}
func TestMoscowManagedBoundedRetrievalFixture(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Name: "Example Building", Address: "Тверская улица 10", Scope: "building", Managed: true, Accuracy: "strict"}
	url := "https://ru.wikipedia.org/wiki/Пример"
	excerpt := "Example Building, Тверская улица 10, Москва, построено в 1900 году."
	fake := &managedFake{docs: []webSearchResult{{URL: url}, {URL: "https://booking.com/hotel/russia/example"}}}
	reads, extracts := 0, 0
	r := &managedRetrieval{search: fake, sourceHosts: map[string]bool{"ru.wikipedia.org": true, "en.wikipedia.org": true}, wait: func(context.Context) error { return nil }, read: func(ctx context.Context, u string) (string, error) {
		reads++
		if u != url {
			t.Fatal(u)
		}
		return excerpt, nil
	}}
	out, e := r.research(context.Background(), req, func(string) {}, func(_ context.Context, p string) (string, error) {
		extracts++
		if !strings.Contains(p, "Москва") || !strings.Contains(p, "original_purpose") {
			t.Fatal(p)
		}
		raw, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "years", Value: "1900", URL: url, Excerpt: excerpt}}})
		return string(raw), nil
	})
	if e != nil || out["years"].Value != "1900" || reads != 1 || extracts != 1 || fake.calls > 2 {
		t.Fatal(out, e, reads, extracts, fake.calls)
	}
}
func TestMoscowCompactBuildingSuffixSourceWindows(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "Новодевичий проезд, 1 с37", Scope: "building"}
	valid := "Москва. Новодевичий проезд, 1, строение 37, построено в 1900 году."
	bad := "Москва. Новодевичий проезд, 1, строение 38, построено в 1900 году."
	if ev := moscowSourceEvidence(req, valid); ev == "" {
		t.Fatal("exact corpus variant rejected")
	}
	if ev := moscowSourceEvidence(req, bad); ev != "" {
		t.Fatal("wrong building accepted", ev)
	}
}
