package pictures

import (
	"context"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
	html5 "golang.org/x/net/html"
)

// ResearchUnifiedFreeBuilding cannot reach SearchWeb or ExtractBuilding.
// It opens only already-attributed, reviewed exact source URLs supplied by
// the server's canonical building projection, with the same source policies.
func (s *Service) ResearchUnifiedFreeBuilding(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
	if s.unifiedRetrieval == nil {
		return citymap.ResearchResult{}, errors.New("free source reader disabled")
	}
	return s.unifiedRetrieval.unifiedFree(ctx, req, stage)
}
func (s *Service) UnifiedFreeReady() bool { return s.unifiedRetrieval != nil }
func (r *managedRetrieval) unifiedFree(ctx context.Context, req citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
	req = localRequest(req)
	out := citymap.ResearchResult{Claims: map[string][]citymap.Fact{}}
	if req.Scope != "building" || len(req.UnifiedFields) == 0 {
		return out, nil
	}
	entry := citymap.TraceRetrieval{Kind: "known_sources", Language: "ru", Status: "completed"}
	entryStarted := time.Now()
	defer func() {
		entry.DurationMS = time.Since(entryStarted).Milliseconds()
		req.Trace.Retrieval(entry)
	}()
	seen := map[string]bool{}
	reads, readable := 0, 0
	failed := false
	for _, target := range req.UnifiedSourceURLs {
		if seen[target] {
			continue
		}
		seen[target] = true
		entry.Results = append(entry.Results, citymap.TraceRetrievalResult{URL: target, Decision: "discovery_only", Reason: "source_not_approved"})
		row := &entry.Results[len(entry.Results)-1]
		u, ok := safeRetrievalURL(target)
		if !ok || !r.sourceHosts[strings.ToLower(u.Hostname())] || !hostKnowsTown(req.City, strings.ToLower(u.Hostname())) || !generalSnippetEligible(req, target) || !unifiedSourcePathAllowed(u) || strings.HasSuffix(strings.ToLower(u.Path), ".pdf") {
			continue
		}
		if reads >= 3 {
			row.Decision, row.Reason = "rejected", "source_limit"
			break
		}
		reads++
		stage("reading_sources")
		rc, cancel := context.WithTimeout(ctx, 10*time.Second)
		readStarted := time.Now()
		page, e := r.read(rc, target)
		cancel()
		row.DurationMS = time.Since(readStarted).Milliseconds()
		row.Decision = "rejected"
		if e != nil {
			row.Reason = tracedReadReason(e)
			if !errors.Is(e, errRetrievalPolicy) && !errors.Is(e, errRetrievalNotAllowed) {
				failed = true
			}
			continue
		}
		stage("checking_sources")
		claims, allowed := freePageClaims(req, target, u, page)
		row.Reason = "page_content"
		if allowed {
			readable++
			row.Reason = "no_exact_evidence"
		}
		if len(claims) > 0 {
			row.Decision, row.Reason = "selected", "source_evidence_selected"
			traceUnifiedClaims(req, row, claims, unifiedPageWindows(req, page))
		}
		for field, values := range claims {
			out.Claims[field] = append(out.Claims[field], values...)
		}
	}
	if readable == 0 && !failed {
		out.UnifiedFreeUnsupported = true
	}
	if failed && len(out.Claims) == 0 {
		return out, errRetrievalUnavailable
	}
	return out, nil
}
func freePageClaims(req citymap.ResearchRequest, target string, u *url.URL, page string) (map[string][]citymap.Fact, bool) {
	out := map[string][]citymap.Fact{}
	policyOK := false
	var root *html5.Node
	if moscowCatalogueTown(req.City) != "" && reviewedHTMLHost(strings.ToLower(u.Hostname())) {
		page, root, policyOK = reviewedHTML(page)
	} else {
		policyOK = unifiedPageAllowed(page)
	}
	if !policyOK {
		return out, false
	}
	structured := map[string][]citymap.Fact{}
	var windows []string
	switch {
	case strings.EqualFold(u.Hostname(), "um.mos.ru"):
		structured = unifiedUMMoscowClaims(req, target, page)
	case root != nil && strings.EqualFold(u.Hostname(), "ru.wikipedia.org"):
		structured = reviewedWikiStructured(req, target, root)
	default:
		structured = unifiedMoscowRecordClaims(req, target, page)
		windows = unifiedPageWindows(req, page)
	}
	if structured == nil {
		structured = map[string][]citymap.Fact{}
	}
	for field, values := range scopedMoscowClaims(req, target, page, root, structured) {
		structured[field] = append(structured[field], values...)
	}
	for field, values := range structured {
		if unifiedFieldRequested(req, field) {
			out[field] = append(out[field], values...)
		}
	}
	for field, values := range deterministicWindows(req, target, windows) {
		out[field] = append(out[field], values...)
	}
	// Keep source-backed observations uncertain unless independent evidence
	// was already established. Mark deterministic extraction explicitly:
	// it is not a new AI call and remains hidden in strict mode if unverified.
	for field, values := range out {
		for i, f := range values {
			if !f.IsVerified() {
				f.Evidence = "free_source_literal"
				if f.Precision == "" {
					f.Precision = "free_source_literal"
				}
			}
			values[i] = f
		}
		out[field] = values
	}
	return out, true
}
func deterministicWindows(req citymap.ResearchRequest, target string, windows []string) map[string][]citymap.Fact {
	out := map[string][]citymap.Fact{}
	// The exact-record window parser already guarantees a literal field.
	// Derive only the literal tail without a model and recheck using the same
	// accepted-claim predicate. Never reinterpret dates or arbitrary prose.
	for _, w := range windows {
		clauses := unifiedClauses(w)
		if len(clauses) < 2 {
			continue
		}
		last := strings.TrimSpace(clauses[len(clauses)-1])
		for _, field := range req.UnifiedFields {
			for _, label := range unifiedFieldLabels[field] {
				text := strings.TrimRight(last, ". ")
				if len(clauses) == 2 && req.Name != "" {
					if tail, ok := stripLiteralPrefix(text, req.Name); ok {
						text = tail
					} else {
						continue
					}
				}
				value, ok := stripLiteralPrefix(text, label)
				if !ok {
					continue
				}
				if field == "years" {
					value = regexp.MustCompile(`^[0-9]{4}(?:[–-][0-9]{4})?$`).FindString(value)
				}
				v, ok := unifiedBoundValue(req, proposedFact{Field: field, Value: value, Excerpt: w})
				if !ok {
					continue
				}
				f := citymap.Fact{Value: v, Source: citymap.Source{URL: target, Match: "exact_public_building"}, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: "free_source_literal"}.WithProvenance(false)
				out[field] = append(out[field], f)
			}
		}
	}
	return out
}

func stripLiteralPrefix(s, prefix string) (string, bool) {
	s = strings.TrimSpace(s)
	p := []rune(prefix)
	r := []rune(s)
	if len(r) <= len(p) || !strings.EqualFold(string(r[:len(p)]), prefix) {
		return "", false
	}
	tail := string(r[len(p):])
	if !strings.ContainsRune(" :–—,-\t\n", []rune(tail)[0]) {
		return "", false
	}
	return strings.TrimSpace(strings.TrimLeft(tail, " :–—,-\t\n")), true
}
