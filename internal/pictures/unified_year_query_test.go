package pictures

import (
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestEveryQueryNamesTheMissingYear(t *testing.T) {
	hosts := map[string]bool{"www.mos.ru": true, "um.mos.ru": true, "www.gov.spb.ru": true, "en.wikipedia.org": true, "th.wikipedia.org": true, "www.nps.gov": true}
	for _, req := range []citymap.ResearchRequest{
		{City: "msk", Address: "Пятницкая улица, 5 с1"},
		{City: "spb", Name: "Дом Зингера", Address: "Невский проспект, 28"},
		{City: "samui", Name: "Pavilion Hotel", Address: "23 Shore Road"},
		{City: "bangkok", Name: "General Post Office", Address: "1160 Charoen Krung Road"},
		{City: "nyc", Name: "Bayard Building", Address: "65 Bleecker Street"},
	} {
		req.Scope = "building"
		req.UnifiedFields = []string{"style"}
		known := len(unifiedQueries(req))
		if known == 0 {
			t.Fatalf("%s: no queries", req.City)
		}
		for _, q := range unifiedQueries(req)[:min(2, known)] {
			if strings.Contains(q.Text, yearQueryWords[q.Language]) {
				t.Errorf("%s: a known year is asked for: %s", req.City, q.Text)
			}
		}
		req.UnifiedFields = []string{"years", "style"}
		queries := targetUnifiedQueries(req, unifiedQueries(req), hosts)
		if len(queries) != known {
			t.Errorf("%s: %d queries instead of %d", req.City, len(queries), known)
		}
		for _, q := range queries {
			if strings.Count(q.Text, yearQueryWords[q.Language]) != 1 {
				t.Errorf("%s: %s", req.City, q.Text)
			}
		}
	}
}
