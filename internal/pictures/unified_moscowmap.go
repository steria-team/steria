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
var moscowMapTitle = regexp.MustCompile(`(?i)^(.+?)\s+на карте москвы\s*:\s*(?:.*,\s*)?год постройки\s*:?\s*([0-9]{4})\s*(?:$|,)`)

func moscowMapHost(raw string) bool {
	u, e := url.Parse(raw)
	if e != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "moscowmap.ru" || host == "www.moscowmap.ru"
}

func moscowMapTitleClaims(req citymap.ResearchRequest, d webSearchResult) (map[string][]citymap.Fact, string) {
	u, ok := safeRetrievalURL(d.URL)
	if !ok || !strings.HasPrefix(u.Path, "/streets/") {
		return nil, "unsafe_url"
	}
	if req.City != "msk" || req.Scope != "building" || !unifiedFieldRequested(req, "years") {
		return nil, "unsupported_field"
	}
	title := safeSnippetText(d.Title, 300)
	m := moscowMapTitle.FindStringSubmatch(title)
	if m == nil {
		return nil, "evidence_value_missing"
	}
	target, _, targetOK := unifiedMoscowRecordAddress(req.Address)
	found, _, foundOK := unifiedMoscowRecordAddress(m[1])
	if !targetOK || !foundOK || found != target {
		return nil, "title_conflict"
	}
	value, _, ok := unifiedMoscowRecordValue("years", m[2])
	// Housing registers write 1917 for "before the revolution, year unknown".
	if !ok || value == "1917" {
		return nil, "invalid_value"
	}
	fact := citymap.Fact{Value: value, Source: citymap.Source{URL: u.String(), Title: "MoscowMap, заголовок в поиске Яндекса", Match: "exact_public_building"}, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: "search_title"}.WithProvenance(false)
	return map[string][]citymap.Fact{"years": {fact}}, "source_evidence_selected"
}

// The last of the three queries asks MoscowMap when the year is missing, so
// the number and the price of the queries stay the same.
func targetMoscowMapQuery(req citymap.ResearchRequest, q []retrievalQuery) []retrievalQuery {
	if req.City != "msk" || !unifiedFieldRequested(req, "years") || len(q) < 3 {
		return q
	}
	if first, _, ok := researchRussianQueryAddress(req.Address); ok {
		q[2].Text = first + " год постройки site:moscowmap.ru"
	}
	return q
}
