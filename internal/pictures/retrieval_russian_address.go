package pictures

import (
	"regexp"
	"strings"
)

// YEAR SEARCH, PROTECTED: see "Protected year search" in AGENTS.md before any
// change here, in researchHouseAt or in the queries of unified_retrieval.go.

// Research uses the same typed house/corpus/structure parser as the exact
// Moscow photo matcher, but handles common punctuation and street types in
// printed address prose. Do not change the independent photo candidate policy.
var (
	researchFraction    = regexp.MustCompile(`([0-9]{1,4})[ \t]*([/-])[ \t]*([0-9]{1,4})`)
	researchHouseLetter = regexp.MustCompile(`(?i)([0-9]{1,4})[ \t]+([a-zа-яё])($|[^\p{L}\p{N}])`)
)

func researchAddressWords(raw string) []string {
	// Before generic tokenization, preserve a spaced fraction and a house
	// letter. "10 / 2" is NOT 10; "10 А" is NOT 10. A dot after 10
	// remains a real boundary: "10. А ..." is not a house letter.
	raw = strings.ToLower(researchPrintedNumber(photoText(raw)))
	raw = researchFraction.ReplaceAllString(raw, "${1}${2}${3}")
	raw = researchHouseLetter.ReplaceAllString(raw, "${1}${2}${3}")
	return strings.Fields(photoAddressText(raw))
}

var researchStreetTypes = map[string]string{
	"улица": "street", "ул": "street", "street": "street", "st": "street",
	"площадь": "square", "пл": "square", "square": "square",
	"проспект": "avenue", "просп": "avenue", "пр-т": "avenue", "пр-кт": "avenue", "avenue": "avenue",
	"переулок": "lane", "пер": "lane", "lane": "lane",
	"шоссе": "highway", "highway": "highway",
	"набережная": "embankment", "наб": "embankment", "embankment": "embankment",
	"бульвар": "boulevard", "б-р": "boulevard", "boulevard": "boulevard",
	"проезд": "passage", "пр-д": "passage", "тупик": "dead_end", "туп": "dead_end",
	"аллея": "alley", "линия": "line", "тракт": "tract", "дорога": "road",
}

// The owner asked on 1 January 2027 to read "Б. Ордынка" as "Большая Ордынка"
// and "Королева" as "Королёва". Only these unambiguous short forms are equated:
// "в" is also a preposition, "н" is both Нижняя and Новая, so neither is here.
var researchStreetSizes = map[string]string{
	"б": "большая", "бол": "большая", "большой": "большая", "большое": "большая", "большие": "большая",
	"м": "малая", "мал": "малая", "малый": "малая", "малое": "малая", "малые": "малая",
}

// A word that makes the street after it a different one: "Большая Бронная
// улица" is not "Бронная улица".
var researchStreetQualifier = regexp.MustCompile(`^(?:нов|стар|верхн|нижн|средн)(?:ая|яя|ый|ий|ой|ое|ее|ые|ие)$|^[0-9]{1,2}-(?:я|й|ая|ый|ой|ий)$`)

func researchStreetContinues(words []string, start int) bool {
	if start == 0 || researchStreetTypes[words[start]] != "" {
		return false
	}
	before := words[start-1]
	return researchStreetSizes[before] != "" || before == "большая" || before == "малая" || researchStreetQualifier.MatchString(before)
}

// The comparison key of a street. It is never shown or searched for.
func researchStreet(words []string) string {
	typ, name, ok := strings.Cut(researchStreetLiteral(words), ":")
	if !ok {
		return ""
	}
	parts := strings.Fields(strings.ReplaceAll(name, "ё", "е"))
	if len(parts) > 1 {
		for i, p := range parts {
			if full := researchStreetSizes[p]; full != "" {
				parts[i] = full
			}
		}
	}
	// Registers write "Парковая 3-я", maps "3-я Парковая": one street.
	if n := len(parts); n > 1 && researchStreetOrdinal.MatchString(parts[n-1]) && !researchStreetOrdinal.MatchString(parts[0]) {
		parts = append([]string{parts[n-1]}, parts[:n-1]...)
	}
	return typ + ":" + strings.Join(parts, " ")
}

var researchStreetOrdinal = regexp.MustCompile(`^[0-9]{1,2}-(?:я|й|ая|ый|ой|ий)$`)

func researchStreetLiteral(words []string) string {
	if len(words) == 0 {
		return ""
	}
	words = append([]string(nil), words...)
	if end := words[len(words)-1]; end == "дом" || end == "д" {
		words = words[:len(words)-1]
	}
	if len(words) < 2 {
		return ""
	}
	// A type is required; do not infer missing street type from a name.
	typ, i := researchStreetTypes[words[0]], 0
	if k := researchStreetTypes[words[len(words)-1]]; k != "" {
		if typ != "" {
			return ""
		}
		typ, i = k, len(words)-1
	}
	if typ == "" {
		return ""
	}
	// Reuse exact street-name validation without altering photo behavior;
	// the placeholder type is replaced by the actual distinct type below.
	words[i] = "улица"
	s := mskStreet(words)
	if !strings.HasPrefix(s, "street:") {
		return ""
	}
	name := strings.TrimPrefix(s, "street:")
	// The two explicitly reviewed transliterated street aliases are only
	// valid for streets, not for squares, lanes or other same-name types.
	if typ != "street" && (name == "тверская" || name == "каховка") {
		original := strings.Join(append(words[:i:i], words[i+1:]...), " ")
		if original != "тверская" && original != "каховка" {
			return ""
		}
	}
	return typ + ":" + name
}

func parseResearchRussianAddress(raw string) (moscowAddress, bool) {
	return parseResearchRussianAddressBy(raw, researchStreet)
}

func parseResearchRussianAddressBy(raw string, streetOf func([]string) string) (moscowAddress, bool) {
	words := researchAddressWords(raw)
	for i := 1; i < len(words); i++ {
		street := streetOf(words[:i])
		if street == "" {
			continue
		}
		house, kind, part, n := researchHouseAt(words[i:])
		if n > 0 && i+n == len(words) {
			return moscowAddress{street, house, kind, part}, true
		}
	}
	return moscowAddress{}, false
}

func additionalResearchAddressPart(words []string) bool {
	if len(words) == 0 {
		return false
	}
	w := words[0]
	switch w {
	case "литера", "лит", "владение", "вл", "блок", "building", "unit", "wing", "помещение", "квартира", "офис", "/", "-":
		return true
	}
	// A further numbered/typed component must not be silently ignored.
	return strings.HasPrefix(w, researchPlot) || researchPartStart.MatchString(w) || researchLongHouse.MatchString(w) ||
		mskPartKind(w) != "" || mskPart.MatchString(w) || mskAttachedPart.MatchString(w) ||
		mskHouse.MatchString(w)
}

func researchRussianAddressMatch(target, raw string) bool {
	addr, ok := parseResearchRussianAddress(target)
	if !ok {
		return false
	}
	words := researchAddressWords(raw)
	_, name, _ := strings.Cut(addr.street, ":")
	found := false
	for start := 0; start < len(words); start++ {
		for i := start + 1; i < len(words) && i-start <= 12; i++ {
			if words[i][0] < '0' || words[i][0] > '9' {
				continue
			}
			street := researchStreet(words[start:i])
			_, candidateName, typed := strings.Cut(street, ":")
			if !typed || candidateName != name || researchStreetContinues(words, start) {
				continue
			}
			house, kind, part, n := researchHouseAt(words[i:])
			if n == 0 {
				continue
			}
			// If the bounded excerpt cites another number/component on the
			// same street too, its subject is ambiguous. Never pick the
			// favorable occurrence out of two different building addresses.
			if street != addr.street || house != addr.house || kind != addr.partType || part != addr.part || additionalResearchAddressPart(words[i+n:]) {
				return false
			}
			found = true
		}
	}
	return found
}

// A contradictory numbered title invalidates a passage even when the
// correct address appears in the same result. Detect short street names too.
func researchRussianTitleAddressConflict(target, title string) bool {
	addr, ok := parseResearchRussianAddress(target)
	if !ok {
		return false
	}
	_, name, _ := strings.Cut(addr.street, ":")
	words := researchAddressWords(title)
	for start := 0; start < len(words); start++ {
		for i := start + 1; i < len(words) && i-start <= 12; i++ {
			if words[i][0] < '0' || words[i][0] > '9' {
				continue
			}
			street := researchStreet(words[start:i])
			_, candidateName, typed := strings.Cut(street, ":")
			if !typed || candidateName != name {
				continue
			}
			house, kind, part, n := researchHouseAt(words[i:])
			if n > 0 && (street != addr.street || house != addr.house || kind != addr.partType || part != addr.part || additionalResearchAddressPart(words[i+n:])) {
				return true
			}
		}
	}
	return false
}

var researchStreetFormat = map[string][2]string{
	"street": {"улица", "ул."}, "square": {"площадь", "пл."}, "avenue": {"проспект", "пр-т"},
	"lane": {"переулок", "пер."}, "highway": {"шоссе", "шоссе"}, "embankment": {"набережная", "наб."},
	"boulevard": {"бульвар", "б-р"}, "passage": {"проезд", "пр-д"}, "dead_end": {"тупик", "туп."},
	"alley": {"аллея", "аллея"}, "line": {"линия", "линия"}, "tract": {"тракт", "тракт"}, "road": {"дорога", "дорога"},
}

// Quote the distinctive street phrase, not one exact punctuation/order
// representation of the whole OSM address. Every number and typed suffix
// is retained in both searches. No added provider calls.
func researchRussianQueryAddress(raw string) (first, second string, ok bool) {
	addr, ok := parseResearchRussianAddressBy(raw, researchStreetLiteral)
	if !ok {
		return "", "", false
	}
	kind, name, ok := strings.Cut(addr.street, ":")
	types, known := researchStreetFormat[kind]
	if !ok || !known || name == "" {
		return "", "", false
	}
	n := queryText(name)
	if n != name {
		return "", "", false
	}
	house, word := addr.house, " дом "
	if plot, ok := strings.CutPrefix(house, "вл"); ok {
		house, word = "вл. "+plot, " владение "
		second = types[1] + ` "` + n + `"` + word + plot
	} else {
		second = types[1] + ` "` + n + `"` + word + house
	}
	first = `"` + n + `" ` + types[0] + " " + house
	// The letter of a корпус is printed as a capital: "корпус В".
	part := strings.ToUpper(addr.part)
	corpus, structure, both := strings.Cut(part, "+")
	switch addr.partType {
	case "corpus":
		first += " корп. " + corpus
		second += " корпус " + corpus
		if both {
			first += " стр. " + structure
			second += " строение " + structure
		}
	case "structure":
		first += " стр. " + part
		second += " строение " + part
	}
	return first, second, true
}
