package pictures

import (
	"net/url"
	"regexp"
	"strings"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

// The owner asked on 1 January 2027 for the search for facts in Mytishchi to be
// the same as in Moscow. Mytishchi is a part of the Moscow catalogue, but many
// of its streets (Мира, Олимпийский проспект) exist in Moscow too. So inside the
// provider it is a town of its own: a check that knows only "msk" says no, and
// every source has to name Mytishchi.

// localRequest turns the locality of the catalogue into the city of a search. A
// locality without rules here stays unknown and finds nothing.
func localRequest(req citymap.ResearchRequest) citymap.ResearchRequest {
	if req.City == "msk" && req.Locality != "" {
		req.City = req.Locality
	}
	return req
}

func moscowCatalogueTown(city string) string {
	switch city {
	case "msk":
		return "Москва"
	case citymap.MytishchiLocality:
		return "Мытищи"
	}
	return ""
}

// The sites of the government of Moscow describe only Moscow.
func hostKnowsTown(city, host string) bool {
	return city != citymap.MytishchiLocality || host != "mos.ru" && !strings.HasSuffix(host, ".mos.ru")
}

var (
	mytishchiBefore = regexp.MustCompile(`(?i)^(?:(?:россия|рф)\s*,\s*)?(?:(?:московская область|московская обл\.?)\s*,\s*)?(?:(?:городской округ|г\.\s*о\.)\s*мытищи\s*,\s*)?(?:город\s+|г\.?\s*)?мытищи\s*,\s*`)
	mytishchiAfter  = regexp.MustCompile(`(?i)\s*(?:,\s*(?:город\s+|г\.?\s*)?мытищи(?:\s*,\s*московская область)?(?:\s*,\s*россия)?|\(г\.\s*мытищи\))$`)
	mytishchiCity   = regexp.MustCompile(`^(?:россия )?(?:московская область )?(?:г |город )?мытищи(?: московская область)?(?: россия)?$`)
)

// townRecordAddress reads a complete address. The second result tells if it
// names the town. A Moscow address is never an address in Mytishchi.
func townRecordAddress(city, raw string) (moscowAddress, bool, bool) {
	if city != citymap.MytishchiLocality {
		return unifiedMoscowRecordAddress(raw)
	}
	raw = strings.TrimSpace(raw)
	named := false
	for _, town := range []*regexp.Regexp{mytishchiBefore, mytishchiAfter} {
		if at := town.FindStringIndex(raw); at != nil {
			raw, named = raw[:at[0]]+raw[at[1]:], true
			break
		}
	}
	a, ok := parseResearchRussianAddress(raw)
	return a, named, ok
}

func townRecordCity(city, raw string) bool {
	if city != citymap.MytishchiLocality {
		return unifiedRecordCity(raw)
	}
	return mytishchiCity.MatchString(normalizeEvidence(raw))
}

// Prawdom has passports of houses in Mytishchi, so the second query asks it for
// the year instead of the Moscow sites. The number of queries is the same.
func mytishchiSiteQueries(req citymap.ResearchRequest, q []retrievalQuery, hosts map[string]bool) []retrievalQuery {
	first, _, ok := researchRussianQueryAddress(req.Address)
	if !ok || len(q) < 2 {
		return q
	}
	if unifiedFieldRequested(req, "years") && hosts[prawdomHost] {
		q[1].Text = first + " Мытищи паспорт дома год постройки site:" + prawdomHost
	} else if hosts["ru.wikipedia.org"] {
		q[1].Text += " site:ru.wikipedia.org"
	}
	return q
}

// mytishchiMapURL gives the address of a house page outside Moscow:
// /adress_all.asp?dom=98655.
func mytishchiMapURL(raw string) (string, bool) {
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" && u.Scheme != "http" || u.User != nil || u.Port() != "" || !moscowMapHost(raw) {
		return "", false
	}
	page := "https://www.moscowmap.ru" + u.EscapedPath() + "?" + u.RawQuery
	return page, houses.MoscowMapPage(page)
}

// A postal code identifies a delivery area, not the city boundary: the same
// 141000 and 141015 are used in other localities of the urban district. Require
// an explicit city marker attached to the exact address of this page.
var (
	mytishchiMapLabel   = regexp.MustCompile(`(?i)\s*\((?:г\.\s*|город\s+)мытищи\)`)
	mytishchiMapTitle   = regexp.MustCompile(`(?i)(на карте москвы) и московской области`)
	mytishchiMapTown    = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])((?:г\.\s*|город\s+)мытищи)(?:$|[^\p{L}\p{N}-])`)
	mytishchiMapInTown  = regexp.MustCompile(`(?i)\s+в$`)
	mapYearAbbreviation = regexp.MustCompile(`(?i)[0-9]{4}\s+г\.\s+(?:постройки|строительства)(?:$|[^\p{L}])`)
	// A house/corpus number is numeric, unlike a named settlement. Do not
	// mistake "д. 15" or "с. 1" for a village. A deliberately conservative
	// locality guard also rejects a competing locality in a later snippet.
	otherMapTown = regexp.MustCompile(`(?i)(?:^|[^\p{L}\p{N}])(?:г\.\s*|г\s+|город\s+|д\.\s*|дер\.\s*|деревня\s+|п\.\s*|пос\.\s*|пос[её]лок\s+|пгт\.?\s*|с\.\s*|село\s+|хутор\s+|станица\s+|насел[её]нный пункт\s+)[\p{L}]`)
)

func plainMytishchiMapText(text string) string {
	return mytishchiMapTitle.ReplaceAllString(mytishchiMapLabel.ReplaceAllString(text, ""), "${1}")
}

// Accept only a city marker which follows the exact address of this source
// page, not a generic mention of the city in nearby descriptions. The address
// may be followed by "(г. Мытищи)" or "в г. Мытищи".
func mytishchiMapAddressLocality(text string, found moscowAddress) bool {
	for _, at := range mytishchiMapTown.FindAllStringSubmatchIndex(text, -1) {
		prefix := strings.TrimRight(text[:at[2]], " ,(")
		prefix = mytishchiMapInTown.ReplaceAllString(prefix, "")
		a, moscow, ok := unifiedMoscowRecordAddress(prefix)
		if ok && !moscow && a == found {
			return true
		}
	}
	return false
}

// mytishchiMapResults rewrites the results in the form the Moscow rules read.
// The exact city must occur at the same building address in one of the results
// for the same canonical page. Any competing named locality rejects the page.
func mytishchiMapResults(d webSearchResult, results []webSearchResult) (webSearchResult, []webSearchResult, bool) {
	if !mytishchiMapTitle.MatchString(d.Title) {
		return d, nil, false
	}
	page, ok := mytishchiMapURL(d.URL)
	title := moscowMapTitle.FindStringSubmatch(safeSnippetText(plainMytishchiMapText(d.Title), 300))
	if !ok || title == nil {
		return d, nil, false
	}
	found, moscow, ok := unifiedMoscowRecordAddress(title[1])
	if !ok || moscow {
		return d, nil, false
	}
	town := false
	for _, r := range append([]webSearchResult{d}, results...) {
		u, ok := mytishchiMapURL(r.URL)
		if !ok || u != page {
			continue
		}
		// A second title of the same page may explicitly name Moscow
		// without a city abbreviation, or a different house.
		if t := moscowMapTitle.FindStringSubmatch(safeSnippetText(plainMytishchiMapText(r.Title), 300)); t != nil {
			if a, moscow, ok := unifiedMoscowRecordAddress(t[1]); ok && (moscow || a != found) {
				return d, nil, false
			}
		}
		for _, text := range moscowMapParts(r) {
			if otherMapTown.MatchString(mapYearAbbreviation.ReplaceAllString(mytishchiMapTown.ReplaceAllString(text, " "), " ")) {
				return d, nil, false
			}
			town = town || mytishchiMapAddressLocality(text, found)
		}
	}
	if !town {
		return d, nil, false
	}
	local := func(r webSearchResult) webSearchResult {
		if u, ok := mytishchiMapURL(r.URL); ok && u == page {
			r.URL = page
		}
		r.Title = plainMytishchiMapText(r.Title)
		for i := range r.About {
			r.About[i] = plainMytishchiMapText(r.About[i])
		}
		for i := range r.Passages {
			r.Passages[i] = plainMytishchiMapText(r.Passages[i])
		}
		return r
	}
	out := make([]webSearchResult, len(results))
	for i, r := range results {
		out[i] = local(r)
	}
	return local(d), out, true
}
