package citymap

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// Safe, bounded counts for diagnosis; no provider result text, address query,
// raw URLs, rejected claim content, account identifier or prompt is stored.
type UnifiedDiagnostics struct {
	SearchQueries    int                     `json:"search_queries"`
	CandidateResults int                     `json:"candidate_results"`
	PDFCandidates    int                     `json:"pdf_candidates"`
	PageReads        int                     `json:"page_reads"`
	PolicyDenied     int                     `json:"policy_denied"`
	ReadFailed       int                     `json:"read_failed"`
	NoExactEvidence  int                     `json:"no_exact_evidence"`
	StructuredClaims int                     `json:"structured_claims"`
	ExtractAttempts  int                     `json:"extract_attempts"`
	ExtractedClaims  int                     `json:"extracted_claims"`
	Hosts            []UnifiedHostDiagnostic `json:"hosts,omitempty"`
	ReadReasons      map[string]int          `json:"read_reasons,omitempty"`
}

// Host diagnostics do not authorize access or resolve candidate names. They
// intentionally omit every URL path, query, fragment, title and snippet. Only
// syntactically public DNS names are retained (no IP/local/private pseudo-TLD).
type UnifiedHostDiagnostic struct {
	Host             string         `json:"host"`
	Results          int            `json:"results"`
	NotApproved      int            `json:"not_approved"`
	UnsafeURL        int            `json:"unsafe_url"`
	Duplicate        int            `json:"duplicate"`
	TitleConflict    int            `json:"title_conflict"`
	PDF              int            `json:"pdf"`
	ReadLimit        int            `json:"read_limit"`
	PolicyDenied     int            `json:"policy_denied"`
	ReadFailed       int            `json:"read_failed"`
	NoExactEvidence  int            `json:"no_exact_evidence"`
	AcceptedEvidence int            `json:"accepted_evidence"`
	ReadReasons      map[string]int `json:"read_reasons,omitempty"`
}

var unifiedDNSLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)
var unifiedDNSTLD = regexp.MustCompile(`^(?:[a-z]{2,63}|xn--[a-z0-9-]{1,59})$`)

func publicUnifiedDiagnosticHost(host string) string {
	host = strings.TrimSuffix(strings.ToLower(strings.TrimSpace(host)), ".")
	if len(host) > 253 || net.ParseIP(host) != nil {
		return ""
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 || !unifiedDNSTLD.MatchString(labels[len(labels)-1]) {
		return ""
	}
	switch labels[len(labels)-1] {
	case "local", "localhost", "internal", "lan", "home", "corp", "private", "intranet", "localdomain", "invalid", "test", "example", "onion":
		return ""
	}
	for _, l := range labels {
		if !unifiedDNSLabel.MatchString(l) {
			return ""
		}
	}
	return host
}

// AddCandidateURL only extracts a normalized hostname; the full URI is
// neither retained nor returned, and no DNS/network lookup is performed.
func (d *UnifiedDiagnostics) AddCandidateURL(raw string) *UnifiedHostDiagnostic {
	if d == nil || len(raw) > 4096 {
		return nil
	}
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Port() != "" {
		return nil
	}
	host := publicUnifiedDiagnosticHost(u.Hostname())
	if host == "" {
		return nil
	}
	for i := range d.Hosts {
		if d.Hosts[i].Host == host {
			d.Hosts[i].Results++
			return &d.Hosts[i]
		}
	}
	if len(d.Hosts) >= 15 {
		return nil
	}
	d.Hosts = append(d.Hosts, UnifiedHostDiagnostic{Host: host, Results: 1})
	return &d.Hosts[len(d.Hosts)-1]
}
func (d *UnifiedHostDiagnostic) Record(reason string) {
	if d == nil {
		return
	}
	switch reason {
	case "not_approved":
		d.NotApproved++
	case "unsafe_url":
		d.UnsafeURL++
	case "duplicate":
		d.Duplicate++
	case "title_conflict":
		d.TitleConflict++
	case "pdf":
		d.PDF++
	case "read_limit":
		d.ReadLimit++
	case "policy_denied":
		d.PolicyDenied++
	case "read_failed":
		d.ReadFailed++
	case "no_exact_evidence":
		d.NoExactEvidence++
	case "accepted_evidence":
		d.AcceptedEvidence++
	}
}

// RecordReadReason refines a single already-recorded denied/failed page read.
// Never store a dynamic error, URL, query or response. Unknown categories
// remain a single bounded counter.
func (d *UnifiedDiagnostics) RecordReadReason(host *UnifiedHostDiagnostic, reason string) {
	if d == nil {
		return
	}
	if !validUnifiedReadReason(reason) {
		reason = "unknown"
	}
	if d.ReadReasons == nil {
		d.ReadReasons = map[string]int{}
	}
	d.ReadReasons[reason]++
	if host != nil {
		if host.ReadReasons == nil {
			host.ReadReasons = map[string]int{}
		}
		host.ReadReasons[reason]++
	}
}

func validUnifiedReadReason(reason string) bool {
	switch reason {
	case "host_or_route", "robots_fetch", "robots_invalid", "robots_disallow", "robots_content",
		"page_fetch", "page_status", "page_mime", "page_header", "page_content", "unknown":
		return true
	}
	return false
}

func validUnifiedReadReasons(counts map[string]int, total int) bool {
	sum := 0
	for reason, n := range counts {
		if !validUnifiedReadReason(reason) || n < 1 || n > 5 || n > total {
			return false
		}
		sum += n
	}
	return sum <= total
}

func validUnifiedHostDiagnostics(rows []UnifiedHostDiagnostic, total int) bool {
	if len(rows) > 15 {
		return false
	}
	seen := map[string]bool{}
	results := 0
	for _, h := range rows {
		if h.Host == "" || publicUnifiedDiagnosticHost(h.Host) != h.Host || seen[h.Host] || h.Results < 1 || h.Results > 15 {
			return false
		}
		seen[h.Host] = true
		sum := 0
		for _, n := range []int{h.NotApproved, h.UnsafeURL, h.Duplicate, h.TitleConflict, h.PDF, h.ReadLimit, h.PolicyDenied, h.ReadFailed, h.NoExactEvidence, h.AcceptedEvidence} {
			if n < 0 || n > h.Results {
				return false
			}
			sum += n
		}
		if sum > h.Results || !validUnifiedReadReasons(h.ReadReasons, h.PolicyDenied+h.ReadFailed) {
			return false
		}
		results += h.Results
	}
	return results <= total
}
func unifiedReadReasonHostTotals(d *UnifiedDiagnostics) bool {
	totals := map[string]int{}
	for _, host := range d.Hosts {
		for reason, n := range host.ReadReasons {
			totals[reason] += n
		}
	}
	for reason, n := range totals {
		if n > d.ReadReasons[reason] {
			return false
		}
	}
	return true
}

func validUnifiedDiagnostics(d *UnifiedDiagnostics) bool {
	if d == nil {
		return true
	} // old journals
	return d.SearchQueries >= 0 && d.SearchQueries <= 3 && d.CandidateResults >= 0 && d.CandidateResults <= 15 && d.PageReads >= 0 && d.PageReads <= 5 && d.PDFCandidates >= 0 && d.PDFCandidates <= d.CandidateResults &&
		d.PolicyDenied >= 0 && d.ReadFailed >= 0 && d.NoExactEvidence >= 0 && d.PolicyDenied+d.ReadFailed+d.NoExactEvidence <= d.PageReads && validUnifiedReadReasons(d.ReadReasons, d.PolicyDenied+d.ReadFailed) &&
		d.StructuredClaims >= 0 && d.StructuredClaims <= 2000 && d.ExtractAttempts >= 0 && d.ExtractAttempts <= 1 && d.ExtractedClaims >= 0 && d.ExtractedClaims <= 15 && validUnifiedHostDiagnostics(d.Hosts, d.CandidateResults) && unifiedReadReasonHostTotals(d)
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
// Expanded retains every accepted source and its original confidence.
// Strict is a presentation-only verified-source view; exact name/address
// remain navigational identity, not a verified historical fact. No mode
// upgrades confidence, changes the durable corpus, or admits another search.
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
		if k == "year_candidate" || k == "osm_start_date_milestone" || k == "address_candidate" {
			// Candidates are contextual observations, never a confirmed year.
			// Even malformed confidence cannot expose them in nonexpanded mode.
			visible[k] = houses.BuildingFact{Confidence: "unknown"}
			continue
		}
		claims := []Fact{}
		if accuracy == "strict" {
			// Selecting strict cannot bless imported/source-reported,
			// map-derived or model-found evidence. Keep only explicitly
			// verified source claims; recompute conflicts exclusively from
			// those claims. A scalar without valid source evidence is not
			// sufficient, including a stale "verified" compatibility value.
			for _, f := range v.Sources {
				if f.Confidence == "verified" && f.IsVerified() {
					claims = append(claims, f)
				}
			}
			projected := houses.BuildBuildingFacts(map[string][]Fact{k: claims})
			if f, ok := projected[k]; ok {
				visible[k] = f
			} else {
				// Unknown registry fields otherwise disappear during
				// canonical assembly. Keep an explicit unknown sentinel so
				// neither UI nor guest projection falls back to the base row.
				visible[k] = houses.BuildingFact{Confidence: "unknown"}
			}
			continue
		}
		filtered := false
		for _, f := range v.Sources {
			if accuracy == "balanced" && (f.Confidence == "ai_found" && (f.Precision == "source_qualified_period" || f.Precision == "source_expanded_literal") || k == "heritage_status" && (f.Source.Match == "thai_register_probable_id" || f.Source.Match == "thai_register_probable_point") || k == "years" && (f.Source.Match == "mytishchi_register_near" || f.Source.Match == "mytishchi_register_unaddressed")) {
				filtered = true
				continue
			}
			claims = append(claims, f)
		}
		if filtered {
			p := houses.BuildBuildingFacts(map[string][]Fact{k: claims})
			if projected, ok := p[k]; ok {
				visible[k] = projected
			} else {
				visible[k] = houses.BuildingFact{Confidence: "unknown"}
			}
		}
	}
	visibilityFields := append(append([]string{}, unifiedFields...), "heritage_status", "year_candidate", "osm_start_date_milestone", "address_candidate")
	if accuracy == "strict" {
		visibilityFields = append(append([]string{}, unifiedFields...), houses.RegisterFieldNames...)
	}
	for _, k := range visibilityFields {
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
