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
// здание 1966 года".
var (
	moscowMapTitle   = regexp.MustCompile(`(?i)^(.+?)\s+на карте москвы(?:\s*:\s*(.*))?$`)
	moscowMapYear    = regexp.MustCompile(`(?i)(?:^|,\s*)год постройки\s*:?\s*([0-9]{4})\s*(?:$|,)`)
	moscowMapSnippet = regexp.MustCompile(`(?i)^([^:]+?)\s*:\s*(?:[а-яё-]+\s+){0,3}здание\s+([0-9]{4})\s+года(?:$|[\s,.])`)
)

const moscowMapSite = " site:moscowmap.ru"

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
	target, _, ok := unifiedMoscowRecordAddress(req.Address)
	if !ok || found == target {
		return ok
	}
	corner := func(a moscowAddress) bool {
		return target.part != "" && !strings.ContainsAny(target.house, "/-") && strings.HasPrefix(a.house, target.house+"/") &&
			a.street == target.street && a.partType == target.partType && a.part == target.part
	}
	at := strings.LastIndex(req.Address, ", ")
	if !corner(found) || at < 0 || req.UnifiedAddressKnown == nil {
		return false
	}
	street, number := req.Address[:at+2], req.Address[at+2:]
	if !strings.HasPrefix(number, target.house) || req.UnifiedAddressKnown(street+found.house+number[len(target.house):]) {
		return false
	}
	for _, r := range results {
		if !moscowMapHost(r.URL) {
			continue
		}
		if m := moscowMapTitle.FindStringSubmatch(safeSnippetText(r.Title, 300)); m != nil {
			if a, _, ok := unifiedMoscowRecordAddress(m[1]); ok && a != found && (a == target || corner(a)) {
				return false
			}
		}
	}
	return true
}

func moscowMapTitleClaims(req citymap.ResearchRequest, d webSearchResult, results []webSearchResult) (map[string][]citymap.Fact, string) {
	u, ok := safeRetrievalURL(d.URL)
	if !ok || !strings.HasPrefix(u.Path, "/streets/") {
		return nil, "unsafe_url"
	}
	if req.City != "msk" || req.Scope != "building" || !unifiedFieldRequested(req, "years") {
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
	year := ""
	if y := moscowMapYear.FindStringSubmatch(m[2]); y != nil {
		year = y[1]
	}
	for _, passage := range d.Passages {
		p := moscowMapSnippet.FindStringSubmatch(passage)
		if p == nil {
			continue
		}
		if a, _, ok := unifiedMoscowRecordAddress(p[1]); !ok || a != found {
			continue
		}
		if year != "" && year != p[2] {
			return nil, "evidence_value_missing" // the page disagrees with itself
		}
		year = p[2]
	}
	if year == "" {
		return nil, "evidence_value_missing"
	}
	value, _, ok := unifiedMoscowRecordValue("years", year)
	// Housing registers write 1917 for "before the revolution, year unknown".
	if !ok || value == "1917" {
		return nil, "invalid_value"
	}
	fact := citymap.Fact{Value: value, Source: citymap.Source{URL: u.String(), Title: "MoscowMap, результат в поиске Яндекса", Match: "exact_public_building"}, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: "search_title"}.WithProvenance(false)
	return map[string][]citymap.Fact{"years": {fact}}, "source_evidence_selected"
}

// The last of the three queries asks MoscowMap when the year is missing, so
// the number and the price of the queries stay the same.
func targetMoscowMapQuery(req citymap.ResearchRequest, q []retrievalQuery) []retrievalQuery {
	if req.City != "msk" || !unifiedFieldRequested(req, "years") || len(q) < 3 {
		return q
	}
	if first, _, ok := researchRussianQueryAddress(req.Address); ok {
		q[2].Text = first + " год постройки" + moscowMapSite
	}
	return q
}
