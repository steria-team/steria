package pictures

import (
	"slices"
	"strings"

	"github.com/steria-team/steria/internal/citymap"
)

// The owner's history names why a page was not read. An unknown cause stays
// unknown instead of being guessed from the error.
func tracedReadReason(e error) string {
	if reason := sourceReadReason(e); reason != "unknown" {
		return reason
	}
	return "source_unavailable"
}

func unifiedTraceFact(field string, fact citymap.Fact, excerpt string) citymap.TraceFact {
	return citymap.TraceFact{Field: field, Value: fact.Value, SourceURL: fact.Source.URL, SourceTitle: fact.Source.Title,
		Precision: fact.Precision, Excerpt: excerpt, Decision: "ai_found", Reason: "accepted_ai_found", Confidence: "ai_found"}
}

// traceUnifiedClaims notes what one opened page gave. Windows are the literal
// records found on it: the one holding the value is kept as its quote.
func traceUnifiedClaims(req citymap.ResearchRequest, page *citymap.TraceRetrievalResult, claims map[string][]citymap.Fact, windows []string) {
	for _, field := range req.UnifiedFields {
		for _, fact := range claims[field] {
			if !slices.Contains(page.Fields, field) {
				page.Fields = append(page.Fields, field)
			}
			quote := ""
			for _, w := range windows {
				if strings.Contains(strings.ToLower(w), strings.ToLower(fact.Value)) {
					quote = w
					break
				}
			}
			req.Trace.Facts([]citymap.TraceFact{unifiedTraceFact(field, fact, quote)})
		}
	}
}
