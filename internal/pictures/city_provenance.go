package pictures

import (
	"net"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Normalize differences in transliteration markers, punctuation and ordinary
// address abbreviations, but preserve address numbers and meaningful words.
// This is not fuzzy matching: similar hotel names and adjacent numbers never
// become interchangeable.
func normalizeEvidence(text string) string {
	text = cleanFeatureText(strings.ReplaceAll(text, "&", " and "))
	parts := strings.FieldsFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) })
	for i, p := range parts {
		switch p {
		case "rd":
			parts[i] = "road"
		case "st":
			parts[i] = "street"
		case "ave":
			parts[i] = "avenue"
		case "moo":
			parts[i] = "mu"
		case "soi":
			parts[i] = "soi"
		}
	}
	return strings.Join(parts, " ")
}
func phraseContains(text, phrase string) bool {
	if phrase == "" {
		return false
	}
	if strings.ContainsFunc(phrase, func(r rune) bool { return unicode.Is(unicode.Thai, r) }) {
		return strings.Contains(text, phrase)
	}
	return strings.Contains(" "+text+" ", " "+phrase+" ")
}
func aliasList(name string) []string {
	aliases := []string{normalizeEvidence(name)}
	for _, sep := range []string{" / ", ";", " ("} {
		if strings.Contains(name, sep) {
			for _, part := range strings.Split(name, sep) {
				part = strings.Trim(part, " )")
				alias := normalizeEvidence(part)
				if utf8.RuneCountInString(alias) >= 5 && !genericIdentity(alias) {
					aliases = append(aliases, alias)
				}
			}
		}
	}
	return aliases
}
func genericIdentity(s string) bool {
	switch s {
	case "", "hotel", "resort", "restaurant", "building", "koh samui", "ko samui", "samui", "thailand", "самуи", "здание", "отель", "гостиница", "โรงแรม", "เกาะสมุย":
		return true
	}
	return false
}
func sameName(target, actual string) bool {
	actual = normalizeEvidence(actual)
	for _, alias := range aliasList(target) {
		if !genericIdentity(alias) && (alias == actual || addressKey(alias) == addressKey(actual)) {
			return true
		}
	}
	return false
}
func nameAppears(target, evidence string) bool {
	for _, alias := range aliasList(target) {
		if !genericIdentity(alias) && utf8.RuneCountInString(alias) >= 5 && phraseContains(evidence, alias) {
			return true
		}
	}
	return false
}
func addressKey(s string) string {
	parts := strings.Fields(normalizeEvidence(s))
	result := make([]string, 0, len(parts))
	for _, p := range parts {
		switch p {
		case "koh", "ko", "samui", "thailand", "surat", "thani", "самуи", "таиланд", "เกาะสมุย", "สมุย", "ประเทศไทย":
			continue
		}
		result = append(result, p)
	}
	return strings.Join(result, " ")
}
func addressEqual(target, actual string) bool {
	return addressKey(target) != "" && addressKey(target) == addressKey(actual)
}
func addressAppears(target, evidence string) bool {
	normalized := normalizeEvidence(target)
	if utf8.RuneCountInString(normalized) < 5 {
		return false
	}
	return phraseContains(evidence, normalized) || phraseContains(addressKey(evidence), addressKey(target))
}
func cityMention(city, text string) bool {
	text = cleanFeatureText(text)
	for _, term := range map[string][]string{"spb": {"санкт-петербург", "st petersburg", "st. petersburg", "saint petersburg", "петербург"}, "samui": {"samui", "самуи", "สมุย"}}[city] {
		if strings.Contains(text, term) {
			return true
		}
	}
	return false
}
func suspiciousSourceHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	return !strings.Contains(host, ".") || net.ParseIP(host) != nil || host == "localhost" || strings.HasSuffix(host, ".local") || strings.HasSuffix(host, ".internal") || strings.HasSuffix(host, ".localhost")
}

// Reject an explicitly mismatching source identity, irrespective of tier.
// Missing source metadata is handled separately by evidence matching.
func declaredIdentityMatches(city, name, address string, f proposedFact) bool {
	if f.MatchedCity != "" && !cityMention(city, f.MatchedCity) {
		return false
	}
	if name != "" && f.MatchedName != "" && !sameName(name, f.MatchedName) {
		return false
	}
	if address != "" && f.MatchedAddress != "" && !addressEqual(address, f.MatchedAddress) {
		return false
	}
	if f.Field == "name" && f.MatchedName != "" && !sameName(f.Value, f.MatchedName) {
		return false
	}
	return true
}
func restrictedListing(target string) bool {
	u, err := url.Parse(target)
	if err != nil {
		return false
	}
	path := strings.ToLower(u.Path)
	// Link to an identifiable public listing only, never a search result.
	switch {
	case strings.Contains(u.Hostname(), "booking."):
		return strings.Contains(path, "/hotel/")
	case strings.Contains(u.Hostname(), "google."):
		return strings.Contains(path, "/maps/place/")
	case strings.Contains(u.Hostname(), "agoda."):
		return strings.Contains(path, "/hotel/")
	case strings.Contains(u.Hostname(), "tripadvisor."):
		return strings.Contains(path, "hotel_review")
	}
	return false
}

// Architectural claims need explicit original construction/design language,
// even in the uncertain tier. Hotel opening, refurbishment and a general
// resort/campus date are not dates about the selected building.
func relaxedArchitecturalEvidence(field, name, value, excerpt string) bool {
	for _, bad := range []string{"renovat", "revitaliz", "refurbish", "restor", "reconstruct", "opened", "opening", "founding", "founded", "established", "inaugurat", "реконструк", "реставрац", "открыт", "реновац", "основан", "обновлен", "interior design", "landscape design", "дизайн интерьера"} {
		if strings.Contains(excerpt, bad) && !strings.Contains(normalizeEvidence(name), bad) {
			return false
		}
	}
	site := normalizeEvidence(name)
	if strings.Contains(site, "resort") || strings.Contains(site, "campus") || strings.Contains(site, "airport") || strings.Contains(site, "курорт") || strings.Contains(site, "аэропорт") {
		specific := false
		for _, part := range []string{"building", "pavilion", "terminal", "wing", "корпус", "терминал", "павильон", "здание", "beachfront", "roadside"} {
			specific = specific || strings.Contains(site, part) || strings.Contains(excerpt, part)
		}
		if !specific {
			return false
		}
		// Keep competing named phases distinct even if the hotel brand matches.
		if strings.Contains(site, "beachfront") && strings.Contains(excerpt, "roadside") || strings.Contains(site, "roadside") && strings.Contains(excerpt, "beachfront") {
			return false
		}
	}
	if field == "years" {
		if !regexp.MustCompile(`^[0-9]{4}([–-][0-9]{4})?$`).MatchString(value) {
			return false
		}
		previous := 0
		for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == '-' || r == '–' }) {
			year, err := strconv.Atoi(part)
			if err != nil || year < 1000 || year > time.Now().Year() || year < previous {
				return false
			}
			previous = year
		}
		return constructionSupports(value, excerpt)
	}
	for _, term := range []string{"original architect", "originally designed", "designed by", "architect", "architecture by", "architectural design", "первоначальный архитектор", "спроектирован", "архитектор", "архитектурное бюро"} {
		if at := strings.Index(excerpt, term); at >= 0 {
			after := excerpt[at+len(term):]
			words := strings.Fields(after)
			if phraseContains(strings.Join(words[:min(10, len(words))], " "), normalizeEvidence(value)) {
				return true
			}
			before := strings.Fields(excerpt[:at])
			if phraseContains(strings.Join(before[max(0, len(before)-6):], " "), normalizeEvidence(value)) {
				return true
			}
		}
	}
	return false
}

var constructionPattern = regexp.MustCompile(`(?:built|constructed|erected|construction completed|construction was completed|building completed|year of construction|construction year|год постройки|построен|построена|построено|строительство завершено)(?: [\p{L}]+){0,3} ([0-9]{4})(?: ([0-9]{4}))?`)

func constructionSupports(value, evidence string) bool {
	want := strings.Fields(normalizeEvidence(value))
	if len(want) == 0 {
		return false
	}
	for _, m := range constructionPattern.FindAllStringSubmatch(normalizeEvidence(evidence), -1) {
		if m[1] == want[0] && (len(want) == 1 || m[2] == want[1]) {
			return true
		}
	}
	return false
}

func relaxedEvidenceReason(city, name, address string, f proposedFact, page string, restricted bool) string {
	evidence := normalizeEvidence(f.Excerpt)
	value := normalizeEvidence(f.Value)
	if !phraseContains(evidence, value) {
		return "evidence_value_missing"
	}
	if restricted && (f.Field != "purpose" && f.Field != "name" || !restrictedListing(f.URL)) {
		return "restricted_listing_not_allowed"
	}
	if page != "" {
		if !cityMention(city, page) {
			return "city_mismatch"
		}
		normalizedPage := normalizeEvidence(page)
		if name != "" && !nameAppears(name, normalizedPage) || address != "" && !addressAppears(address, normalizedPage) {
			return "source_identity_mismatch"
		}
	} else if !cityMention(city, f.Excerpt) {
		return "missing_city_evidence"
	}
	if name != "" && !nameAppears(name, evidence) {
		return "identity_mismatch"
	}
	if name != "" {
		for _, alias := range aliasList(name) {
			for _, suffix := range []string{" annex", " branch", " phase", " roadside", " beachfront"} {
				if !strings.Contains(alias, strings.TrimSpace(suffix)) && phraseContains(evidence, alias+suffix) {
					return "identity_mismatch"
				}
			}
		}
	}
	if address != "" && !addressAppears(address, evidence) {
		return "identity_mismatch"
	}
	if name == "" {
		if address == "" {
			return "address_unidentifiable"
		}
		if !strings.ContainsAny(address, "0123456789") && (len(strings.Fields(addressKey(address))) < 3 || f.MatchedAddress == "" || f.MatchedName == "" || !addressEqual(address, f.MatchedAddress) || !nameAppears(f.MatchedName, evidence)) {
			return "address_unidentifiable"
		}
	}
	if f.Field == "name" && name != "" && !sameName(name, f.Value) {
		return "identity_mismatch"
	}
	if f.Field == "architect" || f.Field == "years" {
		if f.Field == "years" && page != "" && constructionPattern.MatchString(normalizeEvidence(page)) && !constructionSupports(f.Value, page) {
			return "construction_evidence_missing"
		}
		if !relaxedArchitecturalEvidence(f.Field, name, strings.TrimSpace(f.Value), evidence) {
			if f.Field == "years" {
				if strings.Contains(evidence, "opened") || strings.Contains(evidence, "opening") || strings.Contains(evidence, "founded") || strings.Contains(evidence, "established") || strings.Contains(evidence, "открыт") {
					return "opening_not_construction"
				}
				return "construction_evidence_missing"
			}
			return "architectural_evidence_missing"
		}
	}
	return ""
}
