package citymap

import (
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/steria-team/steria/internal/houses"
)

var (
	traceEmail      = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
	tracePhone      = regexp.MustCompile(`\+\d[\d .()\-]{6,}\d|\b\d{8,}\b|\b\d{3}[- .]\d{3}[- .]\d{3,4}\b`)
	traceJWT        = regexp.MustCompile(`\b[A-Za-z0-9_-]{12,}\.[A-Za-z0-9_-]{12,}\.[A-Za-z0-9_-]{12,}\b`)
	traceLongSecret = regexp.MustCompile(`[A-Za-z0-9_\-+/=]{40,}|(?i)(?:AQVN|sk-|ghp_|github_pat_|ya29\.|xoxb-)[A-Za-z0-9_\-+/=]{12,}`)
	traceURLPattern = regexp.MustCompile(`https?://[^\s"<>]+`)
	traceThought    = regexp.MustCompile(`(?is)<think\b[^>]*>.*?</think\s*>`)
	// Suppress whole fragments mentioning credentials or private identity.
	// This is intentionally conservative; missing debug text is safer than
	// attaching private contact/credential content to a persistent trace.
	// "Паспорт дома" is the page of a house on prawdom.ru, not a document.
	housePassport    = regexp.MustCompile(`(?i)паспорт (?:многоквартирного )?(?:дома|здания)(?:$|[^\p{L}])`)
	privateTraceText = regexp.MustCompile(`(?i)(authorization|api[-_ ]?key|bearer[ ]|password|passwd|client[-_ ]?secret|secret|access[-_ ]?token|refresh[-_ ]?token|session[-_ ]?token|cookie|credentials|private resident|resident name|resident|owner name|passport|credit card|payment card|паспорт|секретный ключ|пароль|токен доступа|номер карты|личный телефон|имя жильца|частный владелец)`)
)

func safeTraceText(value string, limit int) string {
	if value == "" {
		return ""
	}
	if privateTraceText.MatchString(housePassport.ReplaceAllString(value, " ")) || strings.Contains(strings.ToLower(value), "<think") {
		return "[скрыто: приватные данные]"
	}
	value = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return ' '
		}
		return r
	}, value)
	value = traceURLPattern.ReplaceAllStringFunc(value, func(raw string) string {
		if safe := safeTraceURL(raw); safe != "" {
			return safe
		}
		return "[ссылка скрыта]"
	})
	value = traceEmail.ReplaceAllString(value, "[email скрыт]")
	value = tracePhone.ReplaceAllString(value, "[номер скрыт]")
	value = traceJWT.ReplaceAllString(value, "[секрет скрыт]")
	value = traceLongSecret.ReplaceAllString(value, "[секрет скрыт]")
	text := []rune(strings.TrimSpace(value))
	if len(text) > limit {
		return string(text[:limit]) + "…"
	}
	return string(text)
}
func safeTraceURL(raw string) string {
	if houses.QueryPage(raw) {
		return raw // the query is the house itself
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.Hostname() == "" || net.ParseIP(u.Hostname()) != nil {
		return ""
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	if !strings.Contains(host, ".") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".localhost") {
		return ""
	}
	if traceEmail.MatchString(u.Path) || traceLongSecret.MatchString(u.Path) || privateTraceText.MatchString(u.Path) {
		return ""
	}
	// Strip any tracking tokens, fragments, query credentials.
	u.RawQuery = ""
	u.ForceQuery = false
	u.Fragment = ""
	if len(u.String()) > 600 {
		return ""
	}
	return u.String()
}

// Only a long path that would otherwise be removed by safeTraceURL
// may retain a public HTTPS origin. This is a display label, not a citation
// or a URL to fetch. Never reveal a redacted path, query or fragment.
func safeRedactedTraceOrigin(raw string) string {
	if len(raw) > 600 {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		!traceLongSecret.MatchString(u.Path) || traceEmail.MatchString(u.Path) || privateTraceText.MatchString(u.Path) || traceJWT.MatchString(u.Path) ||
		strings.ContainsAny(u.Path, "@\\") || strings.ContainsFunc(u.Path, unicode.IsControl) {
		return ""
	}
	return safePublicTraceOrigin(u.Hostname())
}

// The origin on disk contains neither the original path nor any user data.
// An arbitrary source_origin string is not trusted as a safe URL.
func safeStoredTraceOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Path != "" {
		return ""
	}
	origin := safePublicTraceOrigin(u.Hostname())
	if origin != raw {
		return ""
	}
	return origin
}

func safePublicTraceOrigin(host string) string {
	host = strings.ToLower(host)
	// Avoid accidental disclosure via malformed, secret-bearing or private
	// host labels, even though the path itself has already been redacted.
	if len(host) > 253 || traceLongSecret.MatchString(host) || traceEmail.MatchString(host) || privateTraceText.MatchString(host) ||
		!strings.Contains(host, ".") || net.ParseIP(host) != nil || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") ||
		strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".test") || strings.HasSuffix(host, ".invalid") || strings.HasSuffix(host, ".onion") {
		return ""
	}
	for _, label := range strings.Split(host, ".") {
		if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
			return ""
		}
		for _, r := range label {
			if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '-' {
				return ""
			}
		}
	}
	origin := "https://" + host
	if safeTraceURL(origin) == "" {
		return ""
	}
	return origin
}

func sanitizeTraceError(d TraceError) TraceError {
	if !validTraceStage(d.Stage) {
		d.Stage = "research"
	}
	d.Code = safeTraceReason(d.Code)
	if d.HTTPStatus < 100 || d.HTTPStatus > 599 {
		d.HTTPStatus = 0
	}
	switch d.Operation {
	case "chat", "research", "paint", "photo_search":
	default:
		d.Operation = ""
	}
	// Reuse the existing fixed provider code vocabulary; no arbitrary
	// provider error.message, raw payload or refusal text can reach JSON.
	d.ProviderCode = sanitizeRetrieval(TraceRetrieval{ProviderCode: d.ProviderCode}).ProviderCode
	policy := d.ProviderCode == "content_filter" || d.ProviderCode == "content_policy_violation" || d.ProviderCode == "image_content_policy_violation"
	switch d.RefusalCause {
	case "message_refusal", "finish_reason_content_filter":
		if d.Code != "refused" || d.HTTPStatus != 200 || d.Operation != "chat" || d.ProviderCode != "content_filter" {
			d.RefusalCause = ""
		}
	case "provider_http_policy":
		if d.Code != "refused" || d.HTTPStatus < 300 || d.Operation == "" || !policy {
			d.RefusalCause = ""
		}
	default:
		d.RefusalCause = ""
	}
	return d
}

func safeUnifiedMode(mode string) string {
	switch mode {
	case "free", "auto", "manual":
		return mode
	}
	return ""
}

func safeTraceFields(fields []string) []string {
	var out []string
	for _, f := range unifiedFields {
		if fieldIn(fields, f) {
			out = append(out, f)
		}
	}
	return out
}

func traceField(field string) string {
	switch field {
	case "name", "architect", "years", "style", "purpose", "original_purpose", "description":
		return field
	}
	return "unknown"
}
func safeTraceReason(reason string) string {
	switch reason {
	case "pdf_not_supported", "unsafe_url", "title_conflict", "host_or_route", "robots_fetch", "robots_invalid", "robots_disallow", "robots_content", "page_fetch", "page_status", "page_mime", "page_header", "page_content", "no_exact_evidence", "not_opened",
		"expanded_source_normalization", "duplicate_source", "source_not_approved", "source_policy_denied", "source_evidence_selected", "site_scope", "accepted_verified", "accepted_ai_found", "normalized_lodging_name", "normalized_lodging_purpose", "unsupported_field", "invalid_value", "uncited_source", "invalid_source_url", "identity_mismatch", "identity_or_temporal_evidence_mismatch", "declared_identity_mismatch", "unsupported_purpose", "source_unavailable", "source_limit", "restricted_source", "literal_excerpt_mismatch", "city_mismatch", "construction_evidence_missing", "evidence_value_missing", "restricted_listing_not_allowed", "source_identity_mismatch", "missing_city_evidence", "address_unidentifiable", "opening_not_construction", "architectural_evidence_missing", "conflicting_verified_facts", "conflicting_ai_found_facts", "verified_fact_preferred", "corroborates_same_fact", "no_reliable_evidence",
		"not_a_single_file", "unsupported_media", "invalid_photo_url", "license_not_permissive", "missing_author", "restricted_photo", "photo_identity_mismatch", "missing_coordinates", "photo_too_far", "closer_candidate_selected", "nearest_licensed_match", "display_only_match", "derivative_candidate_preferred", "reviewed_exact_subject", "no_candidates", "photo_lookup_failed", "commons_maxlag", "commons_rate_limited", "commons_unavailable", "commons_auth", "commons_api_error", "commons_http_error", "commons_invalid_response", "commons_redirect_denied", "commons_backoff", "commons_request_invalid", "photo_timeout", "photo_cancelled", "photo_network", "photo_search_other",
		"provider_empty_answer", "provider_truncated_answer", "provider_unexpected_finish", "invalid_schema", "invalid_prompt", "refused", "invalid_response", "network", "timeout", "cancelled", "provider_auth", "rate_limited", "provider_unavailable", "provider_request", "invalid_image_input", "storage", "interrupted_unknown", "research_failed", "research_timeout", "photo_search_failed", "research_refresh_failed", "storage_failed", "other":
		return reason
	}
	return "other"
}
func sanitizeTraceFact(f TraceFact) TraceFact {
	f.Field = traceField(f.Field)
	if f.Field == "unknown" || f.Field == "description" {
		f.Value = "[неподдерживаемое поле скрыто]"
	} else {
		f.Value = safeTraceText(f.Value, 160)
	}
	f.SourceURL = safeTraceURL(f.SourceURL)
	switch f.Decision {
	case "verified", "ai_found", "rejected":
	default:
		f.Decision = "rejected"
	}
	f.Reason = safeTraceReason(f.Reason)
	f.Excerpt = safeTraceText(f.Excerpt, 300)
	f.SourceTitle = safeTraceText(f.SourceTitle, 120)
	switch f.Precision {
	case "", "source_structured_record", "source_qualified_period", "source_expanded_literal", "free_source_literal", "literal_public_page", "search_title", "volunteer_directory":
	default:
		f.Precision = ""
	}
	if f.StrictReason != "" {
		f.StrictReason = safeTraceReason(f.StrictReason)
	}
	switch f.Confidence {
	case "verified", "ai_found":
	default:
		f.Confidence = ""
	}
	return f
}
func safePhotoDecision(decision string) string {
	if decision == "accepted" {
		return decision
	}
	return "rejected"
}
func safeSavedFacts(facts map[string]Fact) map[string]Fact {
	result := map[string]Fact{}
	for field, fact := range facts {
		if traceField(field) == "unknown" {
			continue
		}
		fact.Value = safeTraceText(fact.Value, 160)
		fact.Source.URL = safeTraceURL(fact.Source.URL)
		fact.Source.Title = safeTraceText(fact.Source.Title, 120)
		result[field] = fact.WithProvenance(fact.IsVerified())
	}
	return result
}

// Keep only a bounded, sanitized projection of the model's initially proposed
// public facts. Never store hidden reasoning, arbitrary fields, HTTP bodies,
// headers, request prompts, tokens or an unparseable free-form transcript.
func sanitizeRawAnswer(answer string) (text string, truncated bool, status string) {
	if strings.TrimSpace(answer) == "" {
		return "", false, "empty"
	}
	original := answer
	if i := strings.LastIndex(strings.ToLower(answer), "</think>"); i >= 0 {
		answer = answer[i+len("</think>"):]
	}
	answer = traceThought.ReplaceAllString(answer, "")
	if strings.Contains(strings.ToLower(answer), "<think") {
		return "", true, "malformed_hidden"
	}
	start := strings.Index(answer, "{")
	if start < 0 {
		return "", true, "malformed_hidden"
	}
	var raw struct {
		Facts []map[string]json.RawMessage `json:"facts"`
	}
	if err := json.NewDecoder(strings.NewReader(answer[start:])).Decode(&raw); err != nil || raw.Facts == nil {
		return "", true, "malformed_hidden"
	}
	projected := make([]map[string]string, 0, min(12, len(raw.Facts)))
	// Keep fact candidates and their evidence, not arbitrary provider fields.
	for _, candidate := range raw.Facts[:min(12, len(raw.Facts))] {
		p := map[string]string{}
		var field string
		_ = json.Unmarshal(candidate["field"], &field)
		p["field"] = traceField(field)
		if p["field"] == "unknown" || p["field"] == "description" {
			p["value"] = "[неподдерживаемое поле скрыто]"
			projected = append(projected, p)
			truncated = true
			continue
		}
		for _, key := range []string{"value", "url", "excerpt", "matched_name", "matched_address", "matched_city"} {
			var value string
			if json.Unmarshal(candidate[key], &value) != nil {
				continue
			}
			cleaned := safeTraceText(value, 400)
			if key == "url" {
				cleaned = safeTraceURL(value)
			}
			if cleaned != value {
				truncated = true
			}
			if cleaned != "" {
				p[key] = cleaned
			}
		}
		projected = append(projected, p)
	}
	if len(raw.Facts) > len(projected) || answer != original {
		truncated = true
	}
	// Keep output a valid JSON projection even when size is bounded. Drop
	// complete trailing candidates instead of cutting a string in half.
	for {
		data, _ := json.MarshalIndent(map[string]any{"facts": projected}, "", "  ")
		if len([]rune(string(data))) <= 4000 {
			return string(data), truncated, "sanitized_projection"
		}
		if len(projected) == 0 {
			return "", true, "malformed_hidden"
		}
		projected = projected[:len(projected)-1]
		truncated = true
	}
}
