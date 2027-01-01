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

// "Олимпийский проспект д. 19 корпус 1 (г. Мытищи) на карте Москвы и Московской
// области". Titles with a year often leave the town out: "Олимпийский проспект
// д. 15 корпус 16 на карте Москвы и Московской области: индекс 141006, год
// постройки 1968". The postcode names the town then: 141000–141021 are Mytishchi.
var (
	mytishchiMapLabel = regexp.MustCompile(`(?i)\s*\(г\.\s*мытищи\)`)
	mytishchiMapTitle = regexp.MustCompile(`(?i)(на карте москвы) и московской области`)
	mytishchiMapTown  = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:г\.\s*|город\s+)мытищи(?:$|[^\p{L}])|индекс\s*:?\s*1410(?:[01][0-9]|2[01])(?:$|[^0-9])`)
	otherMapTown      = regexp.MustCompile(`(?i)\(г\.[^)]*\)`)
)

// mytishchiMapResults rewrites the results in the form the Moscow rules read.
// It refuses a page that does not say it is in Mytishchi, in its title or in the
// text Yandex shows for it, or that names another town.
func mytishchiMapResults(d webSearchResult, results []webSearchResult) (webSearchResult, []webSearchResult, bool) {
	if !mytishchiMapTitle.MatchString(d.Title) {
		return d, nil, false
	}
	town := false
	for _, r := range append([]webSearchResult{d}, results...) {
		if r.URL != d.URL {
			continue
		}
		for _, text := range moscowMapParts(r) {
			if otherMapTown.MatchString(mytishchiMapLabel.ReplaceAllString(text, "")) {
				return d, nil, false
			}
			town = town || mytishchiMapTown.MatchString(text)
		}
	}
	if !town {
		return d, nil, false
	}
	plain := func(text string) string {
		return mytishchiMapTitle.ReplaceAllString(mytishchiMapLabel.ReplaceAllString(text, ""), "${1}")
	}
	local := func(r webSearchResult) webSearchResult {
		r.Title = plain(r.Title)
		for i := range r.About {
			r.About[i] = plain(r.About[i])
		}
		for i := range r.Passages {
			r.Passages[i] = plain(r.Passages[i])
		}
		return r
	}
	out := make([]webSearchResult, len(results))
	for i, r := range results {
		out[i] = local(r)
	}
	return local(d), out, true
}
