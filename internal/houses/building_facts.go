package houses

import (
	"net"
	"net/url"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// BuildingFact is a derived, public building-scoped field. Value is omitted
// for a tie between contradictory strongest claims. Sources retains the
// accepted claims, never provider payloads or source-page contents.
type BuildingFact struct {
	Value      string         `json:"value,omitempty"`
	Confidence string         `json:"confidence"`
	Conflict   bool           `json:"conflict,omitempty"`
	CheckedAt  string         `json:"checked_at,omitempty"`
	Sources    []ResearchFact `json:"sources,omitempty"`
}

var BuildingFieldNames = []string{"name", "address", "purpose", "original_purpose", "years", "architect", "style"}

// RegisterFieldNames are known only from open registers of houses. Nobody
// searches for them, so a card mentions them only when there is a value.
// "opened" is the year in which a shopping centre opened. It is never the year
// of construction and never fills "years".
// year_candidate is an explicitly unconfirmed year or a set of conflicting
// alternatives. It does not fill years and is never a search target.
// osm_start_date_milestone preserves the raw date from the exact frozen map;
// it is contextual only and never fills years. address_candidate is a
// separately reviewed source address, never canonical identity or a target.
var RegisterFieldNames = []string{"floors", "series", "opened", "heritage_status", "condominium_registered", "year_candidate", "osm_start_date_milestone", "address_candidate"}

var allFieldNames = append(append([]string{}, BuildingFieldNames...), RegisterFieldNames...)

const maxClaimsPerField = 6

func BuildingField(field string) bool {
	for _, f := range allFieldNames {
		if f == field {
			return true
		}
	}
	return false
}
func factKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

// Only exact controlled use labels across languages are equivalent; never
// merge architect names, historical years or building identity by fuzzy text.
func factValueKey(field, value string) string {
	k := factKey(value)
	if field == "purpose" || field == "original_purpose" {
		switch k {
		case "museum", "музей", "พิพิธภัณฑ์":
			return "museum"
		case "hotel", "гостиница", "отель", "โรงแรม":
			return "hotel"
		case "post office", "почта", "почтамт", "ที่ทำการไปรษณีย์":
			return "post office"
		case "school", "школа", "โรงเรียน":
			return "school"
		case "library", "библиотека", "ห้องสมุด":
			return "library"
		case "hospital", "больница", "โรงพยาบาล":
			return "hospital"
		case "office building", "office", "офис", "офисное здание":
			return "office"
		case "residential building", "жилой дом":
			return "residential building"
		case "warehouse", "склад":
			return "warehouse"
		case "theatre", "theater", "театр", "โรงละคร":
			return "theatre"
		case "church", "церковь":
			return "church"
		case "market", "рынок":
			return "market"
		case "bank", "банк":
			return "bank"
		case "palace", "дворец":
			return "palace"
		}
	}
	return k
}
func FactStrength(s string) int {
	switch s {
	case "verified":
		return 4
	case "source_reported":
		return 3
	case "ai_found":
		return 2
	case "map_derived":
		return 1
	}
	return 0
}

var factPhone = regexp.MustCompile(`\+\d{1,3}[0-9 ()-]{7,}\d`)

func safeFactText(s string, max int) bool {
	return s != "" && utf8.ValidString(s) && utf8.RuneCountInString(s) <= max && !strings.ContainsAny(s, "<>@") && !factPhone.MatchString(s) && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}
func safeFactURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && strings.Contains(u.Hostname(), ".") && net.ParseIP(u.Hostname()) == nil && !strings.HasSuffix(u.Hostname(), ".local") && !strings.HasSuffix(u.Hostname(), ".internal") && u.User == nil && u.Port() == "" && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery && len(raw) <= 900 && !strings.ContainsAny(raw, "\r\n\t")
}

// Reviewed immutable building-pack citations may need a precise article
// query or PDF page fragment. These two exact public links are already in the
// frozen Bangkok source manifest. No generic query/fragment exception and no
// AI-produced facts; scope, publisher, source ID, and evidence must all agree.
func safeReviewedPackFactURL(f ResearchFact) bool {
	// The independently reviewed municipal resolution links directly to its
	// exact table page. Do not allow arbitrary fragment-bearing source URLs.
	if f.Confidence == "source_reported" && f.Verified != nil && !*f.Verified && f.Evidence == "reviewed_public_facts" && f.Source.Match == "mapped physical building" && f.Source.SourceID == "nagatinskiy-zaton-2024-12-05-15-01/page-2-row-6" && f.Source.Title == "Совет депутатов Нагатинского Затона" && f.Value == "1966" && f.Precision == "source_building_year" && f.Source.License == "" && f.Source.LicenseURL == "" {
		return f.Source.URL == "https://www.amom-mmv.ru/assets/files/resolutions/%D0%AE%D0%90%D0%9E/%D0%9D%D0%B0%D0%B3%D0%B0%D1%82%D0%B8%D0%BD%D1%81%D0%BA%D0%B8%D0%B9%20%D0%97%D0%B0%D1%82%D0%BE%D0%BD/municzipalnyij-okrug-nagatinskij-zaton-reshenie-soveta-deputatov-ot-05.12.2024-%E2%84%96-15-01.pdf#page=2"
	}
	if f.Confidence != "source_reported" || f.Verified == nil || *f.Verified || f.Evidence != "public_source" || f.Source.Match != "mapped physical building" {
		return false
	}
	switch f.Source.SourceID {
	case "bangkok-landmark-way-231293478":
		return f.Source.Title == "Thailand Post" && f.Source.URL == "https://www.thailandpost.co.th/index.php?addon=article&language=en&page=article_detail&topic_id=2746"
	case "bangkok-landmark-way-245676490":
		return f.Source.Title == "ACCU conservation report" && f.Source.URL == "https://www.nara.accu.or.jp/img/report/report2025.pdf#page=41"
	}
	return false
}

// Generic label is not an identified public building. Retain the original map
// label on legacy fields, but never use it as the compact card identity.
var codeBuildingLabel = regexp.MustCompile(`(?i)^[a-z][a-z0-9/-]{0,2}$`)

func GenericBuildingLabel(raw string) bool {
	s := factKey(raw)
	if s == "" || codeBuildingLabel.MatchString(s) {
		return true
	}
	if strings.ContainsFunc(s, func(r rune) bool { return unicode.Is(unicode.Thai, r) }) {
		if utf8.RuneCountInString(s) < 2 {
			return true
		}
	} else if utf8.RuneCountInString(s) < 3 {
		return true
	}
	if strings.IndexFunc(s, func(r rune) bool { return !unicode.IsDigit(r) }) == -1 {
		return true
	}
	switch s {
	case "building", "house", "hotel", "resort", "shop", "school", "temple", "restaurant", "office", "warehouse", "жилой дом", "здание", "дом", "гостиница", "отель", "школа", "склад", "корпус", "павильон", "อาคาร", "บ้าน", "วัด", "โรงแรม":
		return true
	}
	for _, prefix := range []string{"building ", "block ", "unit ", "tower ", "корпус ", "литера ", "павильон ", "здание "} {
		if v, ok := strings.CutPrefix(s, prefix); ok && utf8.RuneCountInString(v) <= 4 {
			return true
		}
	}
	return false
}

// Only these exact separately reviewed Mytishchi address claims are
// contextual candidates. No generic provider admission or query-URL bypass.
func validMytishchiAddressCandidate(f ResearchFact) bool {
	if f.Confidence != "source_reported" || f.Verified == nil || *f.Verified ||
		f.Evidence != "mytishchi_supplemental_review" || f.Precision != "source_building_address_candidate" ||
		f.Source.Match != "reviewed_exact_subject" {
		return false
	}
	switch f.Source.SourceID {
	case "082f14eb-ebab-40cc-a581-5ac7085c8344":
		return f.Value == "Мытищи, 1-й проезд Матросова, 3" && f.Source.URL == "https://tochno.st/datasets/gisgkh"
	case "34РВ-163/2021/pp.1,3,4":
		return f.Value == "Мытищи, улица Колонцова, строение 4/95" && f.Source.URL == "https://mosreg.ru/download/document/1133269"
	case "court-postal-address":
		return f.Value == "Мытищи, улица Колонцова, 15" && f.Source.URL == "https://mitishy--mo.sudrf.ru/modules.php?name=info_court&rid=1"
	}
	return false
}
func cleanClaim(field string, f ResearchFact) (ResearchFact, bool) {
	if field == "address_candidate" && !validMytishchiAddressCandidate(f) {
		return ResearchFact{}, false
	}

	// Contextual literal from the frozen Mytishchi OSM snapshot only. Never
	// reinterpret it as a construction/completion date or promote a model.
	if field == "osm_start_date_milestone" && (len(f.Value) != 10 || !validFactDate(f.Value) ||
		f.Confidence != "source_reported" || f.Verified == nil || *f.Verified ||
		f.Evidence != "mytishchi_city_year_review" || f.Precision != "source_osm_start_date_literal" ||
		f.Source.Title != "OpenStreetMap: дата start_date, не год постройки" || f.Source.Snapshot != "2027-01-01T00:04:00Z" ||
		!strings.HasPrefix(f.Source.URL, "https://www.openstreetmap.org/way/") && !strings.HasPrefix(f.Source.URL, "https://www.openstreetmap.org/relation/")) {
		return ResearchFact{}, false
	}

	if !BuildingField(field) || !safeFactText(strings.TrimSpace(f.Value), 300) || (!safeFactURL(f.Source.URL) && !safeReviewedPackFactURL(f) && !QueryPage(f.Source.URL) && !(field == "address_candidate" && validMytishchiAddressCandidate(f))) || field == "name" && GenericBuildingLabel(f.Value) {
		return ResearchFact{}, false
	}
	f.Value = strings.TrimSpace(f.Value)
	switch f.Confidence {
	case "verified":
		if f.Verified != nil && !*f.Verified {
			f.Confidence = "ai_found"
		}
	case "source_reported", "ai_found", "map_derived":
	case "":
		if f.IsVerified() {
			f.Confidence = "verified"
		} else {
			f.Confidence = "ai_found"
		}
	default:
		return ResearchFact{}, false
	}
	verified := f.Confidence == "verified"
	f.Verified = &verified
	// Do not allow arbitrary upstream labels or tokens in optional metadata.
	if !safeFactText(f.Source.Title, 160) {
		f.Source.Title = ""
	}
	if !safeFactText(f.Source.SourceID, 180) {
		f.Source.SourceID = ""
	}
	if !safeFactText(f.Source.Match, 80) {
		f.Source.Match = ""
	}
	if !safeFactText(f.Source.License, 80) {
		f.Source.License = ""
	}
	if !safeFactURL(f.Source.LicenseURL) {
		f.Source.LicenseURL = ""
	}
	if !safeFactText(f.Source.Snapshot, 64) {
		f.Source.Snapshot = ""
	}
	if !safeFactText(f.Evidence, 80) {
		f.Evidence = ""
	}
	if !safeFactText(f.Precision, 80) {
		f.Precision = ""
	}
	if !validFactDate(f.CheckedAt) {
		f.CheckedAt = ""
	}
	return f, true
}

// MergeBuildingClaims is deterministic, with bounded evidence. A stronger
// claim can become preferred but never removes a contradictory weaker one
// from the retained evidence merely because the model ran again.
func MergeBuildingClaims(existing map[string][]ResearchFact, sets ...map[string]ResearchFact) map[string][]ResearchFact {
	out := map[string][]ResearchFact{}
	for _, field := range allFieldNames {
		all := append([]ResearchFact(nil), existing[field]...)
		for _, set := range sets {
			if f, ok := set[field]; ok {
				all = append(all, f)
			}
		}
		unique := map[string]ResearchFact{}
		for _, candidate := range all {
			f, ok := cleanClaim(field, candidate)
			if !ok {
				continue
			}
			k := factValueKey(field, f.Value) + "\x00" + f.Source.URL + "\x00" + f.Source.SourceID
			if old, ok := unique[k]; !ok || FactStrength(f.Confidence) > FactStrength(old.Confidence) || FactStrength(f.Confidence) == FactStrength(old.Confidence) && f.CheckedAt > old.CheckedAt {
				unique[k] = f
			}
		}
		var sorted []ResearchFact
		for _, f := range unique {
			sorted = append(sorted, f)
		}
		sort.Slice(sorted, func(i, j int) bool {
			a, b := sorted[i], sorted[j]
			if FactStrength(a.Confidence) != FactStrength(b.Confidence) {
				return FactStrength(a.Confidence) > FactStrength(b.Confidence)
			}
			if factValueKey(field, a.Value) != factValueKey(field, b.Value) {
				return factValueKey(field, a.Value) < factValueKey(field, b.Value)
			}
			if a.Source.URL != b.Source.URL {
				return a.Source.URL < b.Source.URL
			}
			if a.Source.SourceID != b.Source.SourceID {
				return a.Source.SourceID < b.Source.SourceID
			}
			return a.CheckedAt > b.CheckedAt
		})
		// Reserve at least one representative of each value before filling
		// corroborating sources, so repeated equal evidence cannot bury conflicts.
		distinct := map[string]bool{}
		var kept []ResearchFact
		for _, f := range sorted {
			if !distinct[factValueKey(field, f.Value)] && len(kept) < maxClaimsPerField {
				distinct[factValueKey(field, f.Value)] = true
				kept = append(kept, f)
			}
		}
		for _, f := range sorted {
			if len(kept) >= maxClaimsPerField {
				break
			}
			found := false
			for _, k := range kept {
				if factValueKey(field, k.Value) == factValueKey(field, f.Value) && k.Source.URL == f.Source.URL && k.Source.SourceID == f.Source.SourceID {
					found = true
					break
				}
			}
			if !found {
				kept = append(kept, f)
			}
		}
		if len(kept) > 0 {
			out[field] = kept
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func BuildBuildingFacts(claims map[string][]ResearchFact) map[string]BuildingFact {
	normalized := MergeBuildingClaims(claims)
	out := map[string]BuildingFact{}
	for _, field := range allFieldNames {
		f := BuildingFact{Confidence: "unknown"}
		values := normalized[field]
		if len(values) == 0 && slices.Contains(RegisterFieldNames, field) {
			continue
		}
		if len(values) > 0 {
			first := values[0]
			f.Value = first.Value
			f.Confidence = first.Confidence
			f.CheckedAt = first.CheckedAt
			f.Sources = values
			for _, other := range values[1:] {
				if factValueKey(field, other.Value) == factValueKey(field, first.Value) {
					continue
				}
				f.Conflict = true
				if FactStrength(other.Confidence) == FactStrength(first.Confidence) {
					f.Value = ""
					f.Confidence = "conflict"
					f.CheckedAt = ""
				}
			}
		}
		out[field] = f
	}
	return out
}

// The owner regards the old catalogue of Petersburg as verified and reliable
// (1 January 2027), so the strict accuracy keeps it. This is about this one
// dataset: the same source in other cities stays source_reported, and a
// purpose guessed from the name stays map_derived. The old purpose service
// cached a shared model result, not independently verified current use.
func LegacyBuildingFacts(h House) map[string]BuildingFact {
	src := ResearchSource{URL: "https://kontikimaps.ru/how-old/cities250/datasets/", Title: "How old is this house", License: "ODbL-1.0", LicenseURL: "https://opendatacommons.org/licenses/odbl/1-0/", Snapshot: "2024"}
	set := map[string]ResearchFact{}
	verified := true
	add := func(k, v string) {
		if v != "" {
			set[k] = ResearchFact{Value: v, Source: src, Confidence: "verified", Verified: &verified, Evidence: "source_dataset"}
		}
	}
	add("name", h.Name)
	add("address", h.Address)
	for k, p := range map[string]*string{"architect": h.Architect, "years": h.Years, "style": h.Style} {
		if p != nil {
			add(k, *p)
		}
	}
	claims := MergeBuildingClaims(nil, set)
	if h.Purpose != nil {
		for field, value := range map[string]string{"purpose": h.Purpose.Now, "original_purpose": h.Purpose.Was} {
			if value == "" {
				continue
			}
			if h.Purpose.AI && !(field == "original_purpose" && h.Purpose.InferredOriginal) {
				for _, source := range h.Purpose.Sources {
					claims = MergeBuildingClaims(claims, map[string]ResearchFact{field: {Value: value, Source: ResearchSource{URL: source}, Confidence: "ai_found", Evidence: "legacy_ai_citations_shared", CheckedAt: h.Purpose.CheckedAt}})
				}
			} else {
				claims = MergeBuildingClaims(claims, map[string]ResearchFact{field: {Value: value, Source: src, Confidence: "map_derived", Evidence: "name_inference"}})
			}
		}
	}
	return BuildBuildingFacts(claims)
}

func validFactDate(s string) bool {
	if _, e := time.Parse(time.RFC3339, s); e == nil {
		return true
	}
	if _, e := time.Parse(time.DateOnly, s); e == nil {
		return true
	}
	return false
}
