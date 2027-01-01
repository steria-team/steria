package pictures

import (
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// MoscowMap answers automatic readers with a robot check, so its pages are
// never opened. The owner decided on 1 January 2027 that a year printed in the
// title of its result in the paid Yandex Search API may fill an empty year, as
// an unverified finding. This covers no other site, field or passage text.
// Yandex often cuts the title before the year. The owner's examples of the same
// day ask for the year anyway, so the description under the same title is read
// too, if it begins with the same address: "…, дом 9/1 строение 1: кирпичное
// здание 1966 года". The description is the <headline> of the answer; the
// passages are other pieces of the page (live run of 1 January 2027).
var (
	moscowMapTitle   = regexp.MustCompile(`(?i)^(.+?)\s+на карте москвы(?:\s*:\s*(.*))?$`)
	moscowMapYear    = regexp.MustCompile(`(?i)(?:^|,\s*)год постройки\s*:?\s*([0-9]{4})\s*(?:$|,)`)
	moscowMapSnippet = regexp.MustCompile(`(?i)^([^:]+?)(?:\s*:|\s+[—–-])\s*(?:[а-яё-]+\s+){0,3}здание\s+([0-9]{4})\s+(?:года|г\.)(?:$|[\s,.;…])`)
)

// The row of the page's own table, as Yandex prints it.
var moscowMapRow = regexp.MustCompile(`(?:^|\. )Год постройки\s*[.:]\s*([0-9]{4})(?:$|[\s,.;…])`)

const moscowMapSite = " site:moscowmap.ru"
const prawdomSite = " site:" + prawdomHost

func moscowMapHost(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "moscowmap.ru" || host == "www.moscowmap.ru"
}

// A corner house has the number of both streets: the map says "9 с1", the site
// "9/1 с1". They are one house only if the корпус or строение is the same, the
// map has no house "9/1 с1" of its own, and the results name neither "9 с1" nor
// another corner number with this part. A plain "9" is never taken for "9/1".
func moscowMapAddress(req citymap.ResearchRequest, found moscowAddress, results []webSearchResult) bool {
	var others []moscowAddress
	for _, r := range results {
		if !moscowMapHost(r.URL) {
			continue
		}
		if m := moscowMapTitle.FindStringSubmatch(safeSnippetText(r.Title, 300)); m != nil {
			if a, _, ok := unifiedMoscowRecordAddress(m[1]); ok {
				others = append(others, a)
			}
		}
	}
	return exactOrCornerAddress(req, found, others)
}

func cornerNumber(target, a moscowAddress) bool {
	return target.part != "" && !strings.ContainsAny(target.house, "/-") && strings.HasPrefix(a.house, target.house+"/") &&
		a.street == target.street && a.partType == target.partType && a.part == target.part
}

// others are the houses that the same source names on this street.
func exactOrCornerAddress(req citymap.ResearchRequest, found moscowAddress, others []moscowAddress) bool {
	target, _, ok := unifiedMoscowRecordAddress(req.Address)
	if !ok || found == target {
		return ok
	}
	at := strings.LastIndex(req.Address, ", ")
	if !cornerNumber(target, found) || at < 0 || req.UnifiedAddressKnown == nil {
		return false
	}
	street, number := req.Address[:at+2], req.Address[at+2:]
	if !strings.HasPrefix(number, target.house) || req.UnifiedAddressKnown(street+found.house+number[len(target.house):]) {
		return false
	}
	for _, a := range others {
		if a != found && (a == target || cornerNumber(target, a)) {
			return false
		}
	}
	return true
}

// moscowMapTexts keeps the description and the passages of one result. Invisible
// hyphenation is removed: it is no reason to lose the whole text.
func moscowMapTexts(d *webSearchResult, headline, extended retrievalXMLText, passages []retrievalXMLText) {
	clean := func(t retrievalXMLText) string {
		raw := strings.NewReplacer("\u00ad", "", "\u200b", "", "\ufeff", "").Replace(string(t))
		text := safeSnippetText(raw, 1200)
		d.Hidden = d.Hidden || text == "" && strings.TrimSpace(raw) != ""
		return text
	}
	d.About = [2]string{clean(headline), clean(extended)}
	for i, p := range passages[:min(3, len(passages))] {
		d.Passages[i] = clean(p)
	}
}

// moscowMapTextYears reads one text that begins with the address of the house.
// The real answer of 1 January 2027 names it twice: "Ипатьевский переулок,
// 9/1 стр. 1. Ипатьевский переулок, дом 9/1 строение 1 — кирпичное нежилое
// здание 1966 года постройки (3 этажа)… Год постройки. 1966."
func moscowMapTextYears(text string, found moscowAddress) []string {
	same := func(s string) bool {
		a, _, ok := unifiedMoscowRecordAddress(s)
		return ok && a == found
	}
	if t := moscowMapTitle.FindStringSubmatch(text); t != nil {
		if y := moscowMapYear.FindStringSubmatch(t[2]); y != nil && same(t[1]) {
			return []string{y[1]}
		}
		text = t[1] + ": " + t[2]
	}
	// The sentences before the last one must all be the address.
	leads := func(s string) bool {
		if same(s) {
			return true
		}
		for at, r := range s {
			if r == '.' && strings.HasPrefix(s[at:], ". ") && same(s[:at]) && same(s[at+2:]) {
				return true
			}
		}
		return false
	}
	var years []string
	named := false
	if p := moscowMapSnippet.FindStringSubmatch(text); p != nil {
		if !leads(p[1]) {
			return nil
		}
		named, years = true, append(years, p[2])
	}
	for at := 0; !named && at < len(text) && at < 300; at++ {
		named = strings.HasPrefix(text[at:], ". ") && same(text[:at])
	}
	if named {
		for _, y := range moscowMapRow.FindAllStringSubmatch(text, -1) {
			years = append(years, y[1])
		}
	}
	return years
}

func moscowMapParts(d webSearchResult) []string {
	parts := []string{safeSnippetText(d.Title, 300)}
	for _, text := range append(d.About[:], d.Passages[:]...) {
		if text != "" {
			parts = append(parts, text)
		}
	}
	return parts
}

// moscowMapSearched is the text in which the year was looked for. The title has
// its own line in the journal.
func moscowMapSearched(d webSearchResult) []string {
	var out []string
	for i, texts := range [][]string{d.About[:], d.Passages[:]} {
		for _, text := range texts {
			if text != "" {
				out = append(out, [2]string{"Описание: ", "Фрагмент: "}[i]+text)
			}
		}
	}
	if d.Hidden {
		out = append(out, "Часть текста скрыта проверкой безопасности.")
	}
	if len(out) == 0 {
		out = append(out, "Яндекс прислал только заголовок, без описания.")
	}
	return out
}

func moscowMapTitleClaims(req citymap.ResearchRequest, d webSearchResult, results []webSearchResult) (map[string][]citymap.Fact, string) {
	source := d.URL
	if req.City == citymap.MytishchiLocality {
		var ok bool
		if source, ok = mytishchiMapURL(d.URL); !ok {
			return nil, "unsafe_url"
		}
		if d, results, ok = mytishchiMapResults(d, results); !ok {
			return nil, "title_conflict"
		}
	} else if u, ok := safeRetrievalURL(d.URL); !ok || !strings.HasPrefix(u.Path, "/streets/") {
		return nil, "unsafe_url"
	} else {
		source = u.String()
	}
	if moscowCatalogueTown(req.City) == "" || req.Scope != "building" || !unifiedFieldRequested(req, "years") {
		return nil, "unsupported_field"
	}
	m := moscowMapTitle.FindStringSubmatch(safeSnippetText(d.Title, 300))
	if m == nil {
		return nil, "evidence_value_missing"
	}
	found, _, ok := unifiedMoscowRecordAddress(m[1])
	if !ok || !moscowMapAddress(req, found, results) {
		return nil, "title_conflict"
	}
	// Yandex describes one page differently for different queries, so all the
	// answers of this search about it are read. They must agree.
	years := map[string]bool{}
	for _, r := range append([]webSearchResult{d}, results...) {
		if r.URL != d.URL {
			continue
		}
		for _, text := range moscowMapParts(r) {
			for _, year := range moscowMapTextYears(text, found) {
				years[year] = true
			}
		}
	}
	if len(years) != 1 {
		return nil, "evidence_value_missing" // no year, or the page disagrees with itself
	}
	year := ""
	for y := range years {
		year = y
	}
	value, _, ok := unifiedMoscowRecordValue("years", year)
	// Housing registers write 1917 for "before the revolution, year unknown".
	if !ok || value == "1917" {
		return nil, "invalid_value"
	}
	fact := citymap.Fact{Value: value, Source: citymap.Source{URL: source, Title: "MoscowMap, результат в поиске Яндекса", Match: "exact_public_building"}, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: "search_title"}.WithProvenance(false)
	return map[string][]citymap.Fact{"years": {fact}}, "source_evidence_selected"
}

// While the year is missing, the second of the three queries asks Правдом for the
// passport of the house, as it does in Mytishchi: the broad query of 1 January
// 2027 for Космодамианская набережная, 4/22 кВ did not show its page with 1962.
func moscowPrawdomQuery(req citymap.ResearchRequest, q []retrievalQuery, hosts map[string]bool) []retrievalQuery {
	if req.City != "msk" || !unifiedFieldRequested(req, "years") || !hosts[prawdomHost] || len(q) < 3 {
		return q
	}
	if first, _, ok := researchRussianQueryAddress(req.Address); ok {
		q[1].Text = first + " Москва паспорт дома год постройки" + prawdomSite
	}
	return q
}

// The last of the three queries asks MoscowMap when the year is missing, so
// the number and the price of the queries stay the same.
func targetMoscowMapQuery(req citymap.ResearchRequest, q []retrievalQuery) []retrievalQuery {
	if moscowCatalogueTown(req.City) == "" || !unifiedFieldRequested(req, "years") || len(q) < 3 {
		return q
	}
	if first, _, ok := researchRussianQueryAddress(req.Address); ok {
		if req.City != "msk" {
			first += " " + moscowCatalogueTown(req.City)
		}
		q[2].Text = first + " год постройки" + moscowMapSite
	}
	return q
}
