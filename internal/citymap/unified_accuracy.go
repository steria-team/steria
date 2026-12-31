package citymap

import "github.com/steria-team/steria/internal/houses"

// Safe, bounded counts for diagnosis; no provider result text, address query,
// raw URLs, rejected claim content, account identifier or prompt is stored.
type UnifiedDiagnostics struct {
	SearchQueries    int `json:"search_queries"`
	CandidateResults int `json:"candidate_results"`
	PDFCandidates    int `json:"pdf_candidates"`
	PageReads        int `json:"page_reads"`
	PolicyDenied     int `json:"policy_denied"`
	ReadFailed       int `json:"read_failed"`
	NoExactEvidence  int `json:"no_exact_evidence"`
	StructuredClaims int `json:"structured_claims"`
	ExtractAttempts  int `json:"extract_attempts"`
	ExtractedClaims  int `json:"extracted_claims"`
}

func validUnifiedDiagnostics(d *UnifiedDiagnostics) bool {
	if d == nil {
		return true
	} // old journals
	return d.SearchQueries >= 0 && d.SearchQueries <= 3 && d.CandidateResults >= 0 && d.CandidateResults <= 15 && d.PageReads >= 0 && d.PageReads <= 5 && d.PDFCandidates >= 0 && d.PDFCandidates <= d.CandidateResults &&
		d.PolicyDenied >= 0 && d.ReadFailed >= 0 && d.NoExactEvidence >= 0 && d.PolicyDenied+d.ReadFailed+d.NoExactEvidence <= d.PageReads &&
		d.StructuredClaims >= 0 && d.StructuredClaims <= 2000 && d.ExtractAttempts >= 0 && d.ExtractAttempts <= 1 && d.ExtractedClaims >= 0 && d.ExtractedClaims <= 15
}
func UnifiedAccuracy(raw string) (string, bool) {
	switch raw {
	case "", "balanced":
		return "balanced", true
	case "strict", "expanded":
		return raw, true
	default:
		return "", false
	}
}

// The mode is *only* a read projection of the same durable job. A setting
// change cannot change eligibility, cache key, terminal state, cost or reserve.
// Existing authoritative/imported facts stay visible; no verification status
// is upgraded simply because the selected mode is more permissive.
func ProjectUnifiedAccuracy(d UnifiedDetail, accuracy string) UnifiedDetail {
	d.Accuracy = accuracy
	d.FilteredFields = []string{}
	if accuracy == "expanded" {
		return d
	}
	visible := make(map[string]houses.BuildingFact, len(d.BuildingFacts))
	for k, v := range d.BuildingFacts {
		visible[k] = v
		if k == "name" || k == "address" {
			continue
		} // exact map identity is never mode-dependent
		claims := []Fact{}
		filtered := false
		for _, f := range v.Sources {
			if f.Confidence == "ai_found" && (accuracy == "strict" || accuracy == "balanced" && (f.Precision == "source_qualified_period" || f.Precision == "source_expanded_literal")) {
				filtered = true
				continue
			}
			claims = append(claims, f)
		}
		// An old unverified field without a usable citation is not verified.
		if len(v.Sources) == 0 && v.Confidence == "ai_found" && accuracy == "strict" {
			filtered = true
		}
		if filtered {
			p := houses.BuildBuildingFacts(map[string][]Fact{k: claims})
			visible[k] = p[k]
		}
	}
	for _, k := range unifiedFields {
		before, after := d.BuildingFacts[k], visible[k]
		if (before.Value != "" || before.Conflict) && (after.Confidence == "" || after.Confidence == "unknown") && !after.Conflict {
			d.FilteredFields = append(d.FilteredFields, k)
		}
	}
	d.BuildingFacts = visible
	d.MissingFields = targetFields(visible)
	found := []string{}
	for _, f := range d.FoundFields {
		if !fieldIn(d.MissingFields, f) {
			found = append(found, f)
		}
	}
	d.FoundFields = found
	return d
}
