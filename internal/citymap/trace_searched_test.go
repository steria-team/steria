package citymap

import (
	"strings"
	"testing"
)

func TestTraceKeepsBoundedSearchedText(t *testing.T) {
	texts := []string{"Описание: здание 1966 года", "Фрагмент: пишите на owner@example.org", strings.Repeat("я", 900), "4", "5", "6", "7"}
	got := sanitizeRetrieval(TraceRetrieval{Results: []TraceRetrievalResult{{URL: "https://www.moscowmap.ru/a", Searched: texts}}}).Results[0].Searched
	if len(got) != 6 || got[0] != texts[0] || strings.Contains(got[1], "@") || len([]rune(got[2])) > 601 {
		t.Fatalf("%q", got)
	}
	if strings.Contains(texts[1], "скрыт") {
		t.Fatal("the caller's text changed")
	}
}
