package pictures

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"testing"
)

func TestIndependentReviewCrossSubject(t *testing.T) {
	cases := []struct {
		name                  string
		req                   citymap.ResearchRequest
		excerpt, field, value string
	}{
		{"spb years other subject", citymap.ResearchRequest{City: "spb", Name: "Особняк Примерный", Address: "улица Моховая, 10", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"years"}}, "Санкт-Петербург, улица Моховая, 10. Особняк Примерный. Дом Петрова построен в 1871.", "years", "1871"},
		{"msk structured other subject", citymap.ResearchRequest{City: "msk", Name: "Дом Иванова", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"years"}}, "Москва, улица Тверская, 10 к1. Дом Иванова. Дом Петрова. Год постройки: 1972.", "years", "1972"},
		{"spb style other subject", citymap.ResearchRequest{City: "spb", Name: "Особняк Примерный", Address: "улица Моховая, 10", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"style"}}, "Санкт-Петербург, улица Моховая, 10. Особняк Примерный. Дом Петрова построен в стиле готики.", "style", "готики"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			const u = "https://museum.example/building"
			b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: c.field, Value: c.value, URL: u, Excerpt: c.excerpt}}})
			got, e := verifyUnifiedFacts(c.req, string(b), []generalEvidence{{URL: u, Kind: "direct_page", Passages: []string{c.excerpt}}})
			if e != nil {
				t.Fatal(e)
			}
			if len(got.Claims[c.field]) > 0 {
				t.Errorf("cross-subject accepted %+v", got.Claims[c.field])
			}
		})
	}
}

func TestIndependentReviewWindowsAndPositiveControls(t *testing.T) {
	const u = "https://museum.example/building"
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"years", "architect", "style"}}
	named := req
	named.Name = "Дом Иванова"
	check := func(t *testing.T, r citymap.ResearchRequest, field, value, quote string, sources []generalEvidence, want bool) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: field, Value: value, URL: u, Excerpt: quote}}})
		got, e := verifyUnifiedFacts(r, string(b), sources)
		if e != nil {
			t.Fatal(e)
		}
		if (len(got.Claims[field]) > 0) != want {
			t.Fatalf("want accepted=%v, got %+v", want, got.Claims[field])
		}
	}
	t.Run("positive unnamed exact", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Год постройки: 1972."
		check(t, req, "years", "1972", q, []generalEvidence{{URL: u, Kind: "direct_page", Passages: []string{q}}}, true)
	})
	t.Run("positive named exact", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Дом Иванова. Год постройки: 1972."
		check(t, named, "years", "1972", q, []generalEvidence{{URL: u, Kind: "direct_page", Passages: []string{q}}}, true)
	})
	t.Run("positive explicit HTML line break", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Год постройки: 1972."
		windows := unifiedPageWindows(req, "<article>Москва, улица Тверская, 10 к1.<br>Год постройки: 1972.</article>")
		check(t, req, "years", "1972", q, []generalEvidence{{URL: u, Kind: "direct_page", Passages: windows}}, true)
	})
	t.Run("reject sibling unrelated HTML field", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Год постройки: 1972."
		windows := unifiedPageWindows(req, "<article>Москва, улица Тверская, 10 к1.</article><aside>Год постройки: 1972.</aside>")
		check(t, req, "years", "1972", q, []generalEvidence{{URL: u, Kind: "direct_page", Passages: windows}}, false)
	})
	t.Run("reject absent source", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Год постройки: 1972."
		check(t, req, "years", "1972", q, nil, false)
	})
	t.Run("reject snippet instead of opened source", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Год постройки: 1972."
		check(t, req, "years", "1972", q, []generalEvidence{{URL: u, Kind: "search_snippet", Passages: []string{q}}}, false)
	})
	t.Run("reject qualifier omitted by excerpt", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Архитектор здания: Иван Петров"
		actual := q + " (предположительно)."
		windows := unifiedPageWindows(req, "<article>"+actual+"</article>")
		check(t, req, "architect", "Иван Петров", q, []generalEvidence{{URL: u, Kind: "direct_page", Passages: windows}}, false)
	})
	t.Run("reject explicitly unknown architect", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Архитектор здания: не установлен."
		windows := unifiedPageWindows(req, "<article>"+q+"</article>")
		check(t, req, "architect", "не установлен", q, []generalEvidence{{URL: u, Kind: "direct_page", Passages: windows}}, false)
	})
	t.Run("reject false exact range truncation", func(t *testing.T) {
		q := "Москва, улица Тверская, 10 к1. Год постройки: 1972"
		check(t, req, "years", "1972", q, []generalEvidence{{URL: u, Kind: "direct_page", Passages: []string{q + "–1975."}}}, false)
	})
}
func TestIndependentReviewRejectNegatedOrRenovationArchitect(t *testing.T) {
	const u = "https://museum.example/building"
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"architect"}}
	for _, value := range []string{"не Иван Петров", "Иван Петров (архитектор реконструкции)", "Ivan Petrov renovation architect"} {
		t.Run(value, func(t *testing.T) {
			q := "Москва, улица Тверская, 10 к1. Архитектор здания: " + value + "."
			windows := unifiedPageWindows(req, "<article>"+q+"</article>")
			b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "architect", Value: value, URL: u, Excerpt: q}}})
			got, e := verifyUnifiedFacts(req, string(b), []generalEvidence{{URL: u, Kind: "direct_page", Passages: windows}})
			if e != nil {
				t.Fatal(e)
			}
			if len(got.Claims["architect"]) > 0 {
				t.Fatalf("non-original or negated architect accepted %+v", got.Claims)
			}
		})
	}
}
