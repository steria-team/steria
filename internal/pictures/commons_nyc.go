package pictures

import (
	"regexp"
	"strings"
	"unicode"

	"github.com/steria-team/steria/internal/citymap"
)

// nycPhotoAddress locates an entire numbered street address in source
// metadata, accepting only documented spelling/ordinal variants. Reject
// neighboring numbers, joined ranges, and ambiguous multiple addresses.
func nycPhotoAddress(target, text string) (before, after string, found bool) {
	key := citymap.NYCNumericAddressKey(target)
	if key == "" {
		return "", "", false
	}
	// Keep hyphens and slash in number tokens so a range cannot collapse to
	// a matching single house number. The address parser accepts neither.
	clean := strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsNumber(r) || r == '-' || r == '/' {
			return unicode.ToLower(r)
		}
		return ' '
	}, photoText(text))
	words := strings.Fields(clean)
	needle := strings.Fields(key)
	n := len(needle)
	for i, w := range words {
		if w != needle[0] || i > 0 && strings.ContainsFunc(words[i-1], unicode.IsDigit) {
			continue
		}
		// The official alternate street spelling "Avenue of the Americas"
		// has two more tokens than "6 Ave". Other variants retain length.
		for size := max(2, n-2); size <= n+2 && i+size <= len(words); size++ {
			if citymap.NYCNumericAddressKey(strings.Join(words[i:i+size], " ")) != key {
				continue
			}
			if i+size < len(words) && strings.ContainsFunc(words[i+size], unicode.IsDigit) {
				continue
			}
			if found {
				return "", "", false
			}
			before, after, found = strings.Join(words[:i], " "), strings.Join(words[i+size:], " "), true
			break // shortest exact interval, optional qualifier stays outside
		}
	}
	return
}

func nycLocality(text string) bool {
	normalized := normalizeEvidence(text)
	for _, wrong := range []string{"brooklyn", "queens", "bronx", "staten island", "new jersey"} {
		if phraseContains(normalized, wrong) {
			return false
		}
	}
	for _, right := range []string{"manhattan", "new york", "nyc"} {
		if phraseContains(normalized, right) {
			return true
		}
	}
	return false
}

var nycRemainderNumber = regexp.MustCompile(`^[0-9]+(?:[-/][0-9]+)?[a-z]?$`)
var nycRemainderYear = regexp.MustCompile(`^(?:18|19|20)[0-9]{2}$`)

func nycSingleSubjectRemainder(text string) bool {
	words := strings.Fields(text)
	for i, word := range words {
		if !nycRemainderNumber.MatchString(word) {
			continue
		}
		// A terminal four-digit photo/construction year is not another
		// house number. Numbers elsewhere may refer to a second building.
		if nycRemainderYear.MatchString(word) && i == len(words)-1 {
			continue
		}
		return false
	}
	return true
}

func nycCommonsIdentity(req citymap.ResearchRequest, p commonsPage, names []string, addressOnly bool) bool {
	if req.City != citymap.NYCCityID || !req.ExplicitPhoto || req.Scope != "building" || len(p.ImageInfo) != 1 {
		return false
	}
	title := strings.TrimPrefix(p.Title, "File:")
	for _, ext := range []string{".jpg", ".jpeg", ".png"} {
		if strings.HasSuffix(strings.ToLower(title), ext) {
			title = title[:len(title)-len(ext)]
			break
		}
	}
	desc := p.ImageInfo[0].ExtMetadata["ImageDescription"].Value
	if !nycLocality(title + " " + desc) {
		return false
	}
	db, da, descMatches := nycPhotoAddress(req.Address, desc)
	if !descMatches || !nycSingleSubjectRemainder(strings.TrimSpace(db+" "+da)) {
		return false
	}
	if addressOnly {
		tb, ta, titleMatches := nycPhotoAddress(req.Address, title)
		if !titleMatches || !commonsTitleNoise(tb, req.City) || !commonsTitleNoise(ta, req.City) {
			return false
		}
		return moscowExteriorAndSingleSubject(normalizeEvidence(tb + " " + ta + " " + db + " " + da))
	}
	// For a named building the existing exact independent title/description
	// name and exterior checks still apply after the numbered address check.
	named := req
	named.Address = ""
	return managedPhotoIdentity(named, p, names) &&
		moscowExteriorAndSingleSubject(normalizeEvidence(title+" "+db+" "+da))
}
