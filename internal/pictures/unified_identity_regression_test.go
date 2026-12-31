package pictures

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"testing"
)

func TestSecurityReviewCrossSubject(t *testing.T) {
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

func TestUnifiedNoCrossHTMLRecord(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"years"}}
	for _, raw := range []string{
		"<article>Москва, улица Тверская, 10 к1.</article><aside>Год постройки: 1972.</aside>",
		"<table><tr><td>Москва, улица Тверская, 10 к1.</td></tr><tr><td>Год постройки: 1972.</td></tr></table>",
		"<article>Москва, улица Тверская, 10 к1. Год постройки: 1972</article>",
	} {
		if got := unifiedPageWindows(req, raw); len(got) != 0 {
			t.Fatalf("wrong cross record %v", got)
		}
	}
	if got := unifiedPageWindows(req, "<article>Москва, улица Тверская, 10 к1. Год постройки: <strong>1972.</strong></article>"); len(got) != 1 {
		t.Fatal(got)
	}
}

func TestUnifiedRejectTruncatedOrUncertainClaim(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Address: "улица Тверская, 10 к1", Scope: "building", Accuracy: "strict", UnifiedFields: []string{"architect"}}
	const u = "https://museum.example/building"
	excerpt := "Москва, улица Тверская, 10 к1. Архитектор здания: Иван Петров."
	for _, raw := range []string{
		"Москва, улица Тверская, 10 к1. Архитектор здания: Иван Петров, предположительно.",
		"Москва, улица Тверская, 10 к1. Архитектор здания: Иван Петров (вероятно).",
		"Москва, улица Тверская, 10 к1. Архитектор здания: Иван Петров. Телефон 123456789.",
	} {
		b, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: "architect", Value: "Иван Петров", URL: u, Excerpt: excerpt}}})
		got, e := verifyUnifiedFacts(req, string(b), []generalEvidence{{URL: u, Kind: "direct_page", Passages: []string{raw}}})
		if e != nil || len(got.Claims["architect"]) != 0 {
			t.Fatal(got, e)
		}
	}
}
