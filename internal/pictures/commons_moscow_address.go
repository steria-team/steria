package pictures

import (
	"regexp"
	"strings"
	"unicode"
)

type moscowAddress struct{ street, house, partType, part string }

var (
	mskHouse        = regexp.MustCompile(`^([0-9]{1,4}(?:[/\-][0-9]{1,4})?)([a-zа-яё]?)$`)
	mskAttachedPart = regexp.MustCompile(`^([0-9]{1,4}(?:[/\-][0-9]{1,4})?)([a-zа-яё]?)(корпус|корп|к|k|строение|стр|с|s)([0-9]{1,4}[a-zа-яё]?)$`)
	mskPart         = regexp.MustCompile(`^(корпус|корп|к|k|строение|стр|с|s)([0-9]{1,4}[a-zа-яё]?)$`)
	mskPartNumber   = regexp.MustCompile(`^[0-9]{1,4}[a-zа-яё]?$`)
	mskYear         = regexp.MustCompile(`^(?:19|20)[0-9]{2}(?:-[0-9]{2}(?:-[0-9]{2})?)?$`)
)

func mskPartKind(s string) string {
	switch s {
	case "корпус", "корп", "к", "k":
		return "corpus"
	case "строение", "стр", "с", "s":
		return "structure"
	}
	return ""
}

func mskHouseAt(words []string) (house, kind, part string, consumed int) {
	if len(words) == 0 {
		return
	}
	if m := mskAttachedPart.FindStringSubmatch(words[0]); m != nil {
		return m[1] + m[2], mskPartKind(m[3]), m[4], 1
	}
	m := mskHouse.FindStringSubmatch(words[0])
	if m == nil {
		return
	}
	house, consumed = m[1]+m[2], 1
	// "14к 1"/"14k 1" is an explicit corpus, not a letter suffix.
	if k := mskPartKind(m[2]); k != "" && len(words) > 1 && mskPartNumber.MatchString(words[1]) {
		return m[1], k, words[1], 2
	}
	if len(words) > 1 {
		if p := mskPart.FindStringSubmatch(words[1]); p != nil {
			return house, mskPartKind(p[1]), p[2], 2
		}
		if k := mskPartKind(words[1]); k != "" {
			if len(words) < 3 || !mskPartNumber.MatchString(words[2]) {
				return "", "", "", 0
			}
			return house, k, words[2], 3
		}
	}
	return
}

// Only these street names have separately reviewed English literal aliases.
// Do not transliterate arbitrary names, equate unrelated street types, or
// translate a model suggestion into a verified address.
var mskReviewedStreetAliases = map[string]string{
	"каховка": "каховка", "kakhovka": "каховка",
	"тверская": "тверская", "tverskaya": "тверская",
}

func mskStreet(words []string) string {
	if len(words) == 0 {
		return ""
	}
	copyWords := append([]string(nil), words...)
	if copyWords[len(copyWords)-1] == "дом" || copyWords[len(copyWords)-1] == "д" {
		copyWords = copyWords[:len(copyWords)-1]
	}
	if len(copyWords) == 0 {
		return ""
	}
	var typ string
	typeOf := func(s string) string {
		switch s {
		case "улица", "ул", "street", "st":
			return "street"
		case "площадь", "пл", "square":
			return "square"
		case "проспект", "просп", "avenue":
			return "avenue"
		case "переулок", "пер", "lane":
			return "lane"
		case "шоссе", "highway":
			return "highway"
		case "набережная", "наб", "embankment":
			return "embankment"
		case "бульвар", "б-р", "boulevard":
			return "boulevard"
		}
		return ""
	}
	if k := typeOf(copyWords[0]); k != "" {
		typ = k
		copyWords = copyWords[1:]
	}
	if len(copyWords) > 0 {
		if k := typeOf(copyWords[len(copyWords)-1]); k != "" {
			if typ != "" {
				return ""
			}
			typ = k
			copyWords = copyWords[:len(copyWords)-1]
		}
	}
	if len(copyWords) == 0 {
		return ""
	}
	for _, w := range copyWords {
		if mskPartKind(w) != "" || mskPart.MatchString(w) || mskHouse.MatchString(w) || mskAttachedPart.MatchString(w) || w == "дом" || w == "д" {
			return ""
		}
	}
	base := strings.Join(copyWords, " ")
	if a, ok := mskReviewedStreetAliases[base]; ok && (typ == "street" || typ == "") {
		base, typ = a, "street"
	}
	if typ == "" || !strings.ContainsFunc(base, unicode.IsLetter) {
		return ""
	}
	return typ + ":" + base
}

func parseMoscowAddress(raw string) (moscowAddress, bool) {
	words := strings.Fields(photoAddressText(raw))
	for i := 1; i < len(words); i++ {
		street := mskStreet(words[:i])
		if street == "" {
			continue
		}
		house, kind, part, n := mskHouseAt(words[i:])
		if n > 0 && i+n == len(words) {
			return moscowAddress{street, house, kind, part}, true
		}
	}
	return moscowAddress{}, false
}

func mskPhotoTitle(raw string) string {
	raw = strings.TrimPrefix(raw, "File:")
	for _, ext := range []string{".jpg", ".jpeg", ".png"} {
		if strings.HasSuffix(strings.ToLower(raw), ext) {
			return raw[:len(raw)-len(ext)]
		}
	}
	return raw
}

type mskAddressMatch struct{ before, after []string }

// Match a single full street+number+part, never just a numeric substring.
// The caller handles surrounding subject evidence separately.
func matchMoscowAddress(addr moscowAddress, raw string) (mskAddressMatch, bool) {
	words := strings.Fields(photoAddressText(raw))
	for start := 0; start < len(words); start++ {
		for i := start + 1; i < len(words) && i-start <= 8; i++ {
			if mskStreet(words[start:i]) != addr.street {
				continue
			}
			house, kind, part, n := mskHouseAt(words[i:])
			if n == 0 || house != addr.house || kind != addr.partType || part != addr.part {
				continue
			}
			after := words[i+n:]
			if len(after) > 0 {
				// An additional building/unit marker or adjacent number means
				// the address is not a single exact subject.
				w := after[0]
				if mskPartKind(w) != "" || mskPart.MatchString(w) || mskAttachedPart.MatchString(w) ||
					(mskHouse.MatchString(w) && !mskYear.MatchString(w)) {
					continue
				}
			}
			return mskAddressMatch{words[:start], after}, true
		}
	}
	return mskAddressMatch{}, false
}

func mskAddressTitleNoise(words []string) bool {
	dated := false
	for _, w := range words {
		if commonsTitleFiller[w] || metroPhotoCityWord("msk", w) {
			continue
		}
		if mskYear.MatchString(w) {
			dated = true
			continue
		}
		// Numbered filename suffix is only allowed following an explicit date.
		if dated && strings.IndexFunc(w, func(r rune) bool { return !unicode.IsDigit(r) }) == -1 && len(w) <= 12 {
			continue
		}
		return false
	}
	return true
}

func mskAddressExteriorIdentity(addr moscowAddress, p commonsPage) bool {
	title := mskPhotoTitle(p.Title)
	desc := p.ImageInfo[0].ExtMetadata["ImageDescription"].Value
	t, ok := matchMoscowAddress(addr, title)
	if !ok || !mskAddressTitleNoise(t.before) || !mskAddressTitleNoise(t.after) {
		return false
	}
	d, ok := matchMoscowAddress(addr, desc)
	if !ok {
		return false
	}
	remaining := append(append(append(append([]string(nil), t.before...), t.after...), d.before...), d.after...)
	return mskSingleAddressRemainder(d) && moscowExteriorAndSingleSubject(normalizeEvidence(strings.Join(remaining, " ")))
}

func mskSingleAddressRemainder(m mskAddressMatch) bool {
	// Other house/corpus tokens, including a second numeric street address,
	// are incompatible with a verified individual building exterior.
	for _, w := range append(append([]string(nil), m.before...), m.after...) {
		if mskAttachedPart.MatchString(w) || mskPart.MatchString(w) || mskPartKind(w) != "" || mskHouse.MatchString(w) && !mskYear.MatchString(w) {
			return false
		}
	}
	return true
}

func moscowExteriorAndSingleSubject(text string) bool {
	for _, bad := range []string{"near", "nearby", "opposite", "adjacent", "next to", "behind", "beside", "view from", "looking from", "from the", "annex", "branch", "wing", "pavilion", "interior", "room", "rooms", "campus", "grounds", "complex", "sign", "signboard", "map", "aerial", "inside", "рядом", "соседний", "соседние", "напротив", "павильон", "внутри", "комплекс", "панорама", "улицы", "квартал", "buildings", "towers", "blocks", "streetscape", "panorama", "group of buildings", "residential complex", "несколько зданий", "группа зданий", "жилые дома", "дома", "корпуса", "башни", "вид на район"} {
		if phraseContains(text, bad) {
			return false
		}
	}
	for _, cue := range []string{"facade", "façade", "exterior", "front", "фасад", "внешний вид"} {
		if phraseContains(text, cue) {
			return true
		}
	}
	return false
}

// English query only for previously reviewed street aliases and plain numeric
// house/corpus tokens. No guessed transliteration of a Cyrillic house letter.
func (a moscowAddress) reviewedEnglishQuery() string {
	var street string
	switch a.street {
	case "street:каховка":
		street = "Kakhovka Street"
	case "street:тверская":
		street = "Tverskaya Street"
	default:
		return ""
	}
	if strings.ContainsFunc(a.house, unicode.IsLetter) || strings.ContainsFunc(a.part, unicode.IsLetter) {
		return ""
	}
	text := street + " " + a.house
	switch a.partType {
	case "corpus":
		text += " k" + a.part
	case "structure":
		text += " s" + a.part
	}
	return text
}

// Exact file query, not a search operator or downloadable source URL.
func safeMskDirectTitle(title string) bool {
	name, ok := strings.CutPrefix(title, "File:")
	return ok && len(name) > 0 && len(name) <= 240 &&
		!strings.ContainsAny(name, `/\%:;|#?[]{}<>`) &&
		!strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}
