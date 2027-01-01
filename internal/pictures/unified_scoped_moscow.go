package pictures

import (
	"bytes"
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
	html5 "golang.org/x/net/html"
)

const umIntroDescriptionClass = "ItemDetailPageLayout-module-scss-module__EUcvsa__card__descr"
const umIntroTitleClass = "ItemDetailPageLayout-module-scss-module__EUcvsa__card__title"

// Source-specific DOM selectors were observed on the canonical public
// pages. Exact class tokens fail closed on site layout changes; do not
// fall back to recommendations, biographies, footer or arbitrary prose.
func htmlAttr(n *html5.Node, key string) string {
	for _, a := range n.Attr {
		if a.Key == key {
			return a.Val
		}
	}
	return ""
}
func htmlHasClass(n *html5.Node, class string) bool {
	for _, c := range strings.Fields(htmlAttr(n, "class")) {
		if c == class {
			return true
		}
	}
	return false
}
func reviewedNodes(root *html5.Node, match func(*html5.Node) bool) []*html5.Node {
	out := []*html5.Node{}
	if root == nil {
		return out
	}
	var walk func(*html5.Node)
	walk = func(n *html5.Node) {
		if n.Type == html5.ElementNode && match(n) {
			out = append(out, n)
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			walk(c)
		}
	}
	walk(root)
	return out
}
func reviewedOne(root *html5.Node, match func(*html5.Node) bool) *html5.Node {
	x := reviewedNodes(root, match)
	if len(x) != 1 {
		return nil
	}
	return x[0]
}
func reviewedHidden(n *html5.Node) bool {
	for _, a := range n.Attr {
		if a.Key == "hidden" || a.Key == "aria-hidden" && strings.EqualFold(a.Val, "true") {
			return true
		}
		if a.Key == "style" {
			s := strings.ToLower(strings.ReplaceAll(a.Val, " ", ""))
			if strings.Contains(s, "display:none") || strings.Contains(s, "visibility:hidden") {
				return true
			}
		}
	}
	return false
}

// A paragraph/title is a coherent visible inline subtree, never a flattened
// article. Drop hidden, active, nested block or foreign markup; a citation
// does not contribute substantive text, and cross-building links are unsafe.
func reviewedInlineText(root *html5.Node) (string, bool) {
	if root == nil || !reviewedVisible(root) {
		return "", false
	}
	var b strings.Builder
	var walk func(*html5.Node) bool
	walk = func(n *html5.Node) bool {
		if n.Type == html5.TextNode {
			b.WriteString(n.Data)
			return b.Len() <= 4000
		}
		if n.Type == html5.CommentNode {
			return true
		}
		if n.Type != html5.ElementNode || reviewedHidden(n) || n.Namespace != "" {
			return false
		}
		switch n.Data {
		case "sup":
			b.WriteByte(' ')
			return true // footnote reference, not source prose
		case "br":
			b.WriteString(" ")
			return true
		case "a":
			h := htmlAttr(n, "href")
			if strings.Contains(h, "/houses/") || strings.Contains(h, "/places/") {
				return false
			}
		case "span", "b", "strong", "i", "em", "small", "sub", "p", "h1", "caption", "th":
		default:
			return false
		}
		for c := n.FirstChild; c != nil; c = c.NextSibling {
			if !walk(c) {
				return false
			}
		}
		return true
	}
	if !walk(root) {
		return "", false
	}
	text := strings.Join(strings.Fields(b.String()), " ")
	return text, !strings.Contains(text, reviewedGap)
}
func reviewedDirectParagraphs(root *html5.Node) ([]string, bool) {
	if root == nil || !reviewedVisible(root) {
		return nil, false
	}
	out := []string{}
	for n := root.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == html5.TextNode && strings.Contains(n.Data, reviewedGap) {
			return nil, false
		}
		if n.Type != html5.ElementNode || n.Data != "p" {
			continue
		}
		// Unknown or restricted material inside the selected lead
		// makes the body scope uncertain. Unaffected structured
		// fields remain independent of the body.
		p, ok := reviewedInlineText(n)
		if !ok {
			return nil, false
		}
		if p == "" {
			continue
		}
		out = append(out, p)
		if len(out) > 12 {
			return nil, false
		}
	}
	return out, len(out) > 0
}
func reviewedUMParagraphs(root *html5.Node, name string) ([]string, bool) {
	main := reviewedOne(root, func(n *html5.Node) bool { return n.Data == "main" })
	intro := reviewedOne(main, func(n *html5.Node) bool { return n.Data == "div" && htmlAttr(n, "id") == "intro" })
	title := reviewedOne(intro, func(n *html5.Node) bool { return n.Data == "h1" && htmlHasClass(n, umIntroTitleClass) })
	actual, ok := reviewedInlineText(title)
	if !ok || normalizeEvidence(actual) != normalizeEvidence(name) || !unifiedRecordPhysical(actual) {
		return nil, false
	}
	desc := reviewedOne(intro, func(n *html5.Node) bool { return n.Data == "div" && htmlHasClass(n, umIntroDescriptionClass) })
	return reviewedDirectParagraphs(desc)
}
func reviewedVisible(n *html5.Node) bool {
	for p := n; p != nil; p = p.Parent {
		if reviewedHidden(p) || p.Namespace != "" || p.Data == "script" || p.Data == "style" || p.Data == "noscript" || p.Data == "template" {
			return false
		}
	}
	return true
}
func reviewedWikiInfobox(n *html5.Node) bool {
	if n.Data != "table" {
		return false
	}
	for _, cl := range strings.Fields(htmlAttr(n, "class")) {
		if cl == "infobox" || cl == "infobox-v2" || cl == "infobox-v3" || cl == "infobox_v2" {
			return true
		}
	}
	return false
}
func reviewedWikiTableVisible(n *html5.Node) bool {
	return n != nil && reviewedVisible(n) && len(reviewedNodes(n, reviewedHidden)) == 0
}
func reviewedWikiStructured(req citymap.ResearchRequest, sourceURL string, root *html5.Node) map[string][]citymap.Fact {
	// No raw hidden ancestor/table may be interpreted as a visible
	// source record. Keep all visible candidate infoboxes together so
	// the existing exact uniqueness rule detects a competing record.
	var b bytes.Buffer
	for _, n := range reviewedNodes(root, reviewedWikiInfobox) {
		if !reviewedWikiTableVisible(n) {
			continue
		}
		if html5.Render(&b, n) != nil || b.Len() > 1<<20 {
			return nil
		}
	}
	return unifiedMoscowRecordClaims(req, sourceURL, b.String())
}
func reviewedWikiParagraphs(root *html5.Node, req citymap.ResearchRequest, sourceURL string) ([]string, bool) {
	main := reviewedOne(root, func(n *html5.Node) bool { return n.Data == "main" && htmlAttr(n, "id") == "content" })
	title := reviewedOne(main, func(n *html5.Node) bool { return n.Data == "h1" && htmlAttr(n, "id") == "firstHeading" })
	name, ok := reviewedInlineText(title)
	if !ok || !unifiedRecordPhysical(name) {
		return nil, false
	}
	content := reviewedOne(main, func(n *html5.Node) bool { return htmlAttr(n, "id") == "mw-content-text" })
	article := reviewedOne(content, func(n *html5.Node) bool { return n.Data == "div" && htmlHasClass(n, "mw-parser-output") })
	header := reviewedOne(article, reviewedWikiInfobox)
	if !reviewedWikiTableVisible(header) {
		return nil, false
	}
	caption := reviewedOne(header, func(n *html5.Node) bool { return n.Data == "caption" })
	recordName, ok := reviewedInlineText(caption)
	if !ok || normalizeEvidence(recordName) != normalizeEvidence(name) {
		return nil, false
	}
	// Bind the exact *same lead infobox*, rather than accepting the
	// address of a separate matching table elsewhere in the document.
	var tab bytes.Buffer
	if html5.Render(&tab, header) != nil || unifiedMoscowRecordClaims(req, sourceURL, tab.String()) == nil {
		return nil, false
	}
	// Only the lead section before history/other subject sections, exact
	// HTML shape observed on the reviewed Vector article. No sidebar links.
	var lead *html5.Node
	for n := article.FirstChild; n != nil; n = n.NextSibling {
		if n.Type == html5.ElementNode && n.Data == "section" {
			lead = n
			break
		}
	}
	if lead == nil {
		return nil, false
	}
	// The identity table is the article's lead table, not a later building.
	inLead := false
	for n := header; n != nil; n = n.Parent {
		if n == lead {
			inLead = true
			break
		}
	}
	if !inLead {
		return nil, false
	}
	return reviewedDirectParagraphs(lead)
}

func scopedOtherAddress(target moscowAddress, text string) bool {
	words := researchAddressWords(text)
	for start := 0; start < len(words); start++ {
		for i := start + 1; i < len(words) && i-start <= 12; i++ {
			if words[i][0] < '0' || words[i][0] > '9' {
				continue
			}
			street := researchStreet(words[start:i])
			if street == "" {
				continue
			}
			house, kind, part, n := researchHouseAt(words[i:])
			if n == 0 {
				continue
			}
			if (moscowAddress{street, house, kind, part}) != target || additionalResearchAddressPart(words[i+n:]) {
				return true
			}
		}
	}
	return false
}

var scopedNumberedBuilding = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:дом|д[.]|корпус|строение|стр[.])\s*(?:№\s*)?[0-9]{1,4}(?:[а-яёa-z]|[/–-][0-9]{1,4})?(?:$|[^\p{L}\p{N}])`)
var scopedClausePattern = map[string]*regexp.Regexp{
	"years":            regexp.MustCompile(`(?i)^(?:это здание|этот дом|здание|дом|особняк|дворец|храм|церковь) (?:был[оа]? )?(?:построен[оа]?|возвед[её]н[оа]?) в ([0-9]{4}(?:[-–—][0-9]{4})?) (?:году|годах)\.?$`),
	"architect":        regexp.MustCompile(`^(?:Архитектор этого здания|Архитектор здания|Первоначальный архитектор здания|Проект здания разработал архитектор)\s*[:—–-]?\s+((?:[А-ЯЁ][.] ?){1,2}[А-ЯЁ][а-яё-]+|[А-ЯЁ][а-яё-]+ [А-ЯЁ][а-яё-]+)\.?$`),
	"style":            regexp.MustCompile(`(?i)^(?:это здание|этот дом|здание|дом|особняк|дворец|храм|церковь) (?:был[оа]? )?(?:построен[оа]?|выполнен[оа]?) в (?:архитектурном )?стиле ([а-яё -]{3,50})\.?$`),
	"original_purpose": regexp.MustCompile(`(?i)^(?:первоначально )?(?:это здание|этот дом|здание|дом|особняк) (?:был[оа]? )?построен[оа]? как ([а-яё -]{3,70})\.?$`),
	"purpose":          regexp.MustCompile(`(?i)^(?:сегодня|в настоящее время) (?:это здание|этот дом|здание|дом|особняк) используется как ([а-яё -]{3,70})\.?$`),
}

func scopedMoscowClaims(req citymap.ResearchRequest, sourceURL, page string, root *html5.Node, structured map[string][]citymap.Fact) map[string][]citymap.Fact {
	if moscowCatalogueTown(req.City) == "" || req.Scope != "building" || root == nil || structured == nil {
		return nil
	}
	u, ok := safeRetrievalURL(sourceURL)
	if !ok {
		return nil
	}
	addr, ok := parseResearchRussianAddress(req.Address)
	if !ok {
		return nil
	}
	var paragraphs []string
	var source citymap.Source
	switch u.Hostname() {
	case "um.mos.ru":
		rec, s, valid := unifiedUMMoscowIdentity(req, sourceURL, page)
		if !valid {
			return nil
		}
		source = s
		paragraphs, ok = reviewedUMParagraphs(root, rec.Name)
	case "ru.wikipedia.org":
		// Existing structured admission already proved exactly one
		// physical record, full address+city and no competing record.
		// The DOM lead title/caption must additionally agree.
		paragraphs, ok = reviewedWikiParagraphs(root, req, sourceURL)
		source = citymap.Source{URL: u.String(), Match: "exact_public_building", Title: "Википедия", License: "CC BY-SA 4.0", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/"}
	default:
		return nil
	}
	if !ok {
		return nil
	}
	// A second physical address or multi-building scope anywhere in
	// the admitted paragraphs invalidates *all* body claims.
	for _, p := range paragraphs {
		if scopedOtherAddress(addr, p) || scopedNumberedBuilding.MatchString(p) && !researchRussianAddressMatch(req.Address, p) {
			return nil
		}
		low := normalizeEvidence(p)
		for _, bad := range []string{"ансамбл", "комплекс зданий", "группа зданий", "группа домов", "несколько зданий", "соседн", "другой дом", "другого дома", "другой корпус", "флигел", "напротив здания", "напротив дома"} {
			if strings.Contains(low, bad) {
				return nil
			}
		}
	}
	found := map[string]string{}
	conflict := map[string]bool{}
paragraphLoop:
	for _, p := range paragraphs {
		if len(p) > 500 || unifiedContact.MatchString(p) || privateEvidence.MatchString(p) || unifiedNegativeClaim.MatchString(normalizeEvidence(p)) {
			continue
		}
		low := normalizeEvidence(p)
		for _, bad := range []string{"перестро", "реконструк", "реставрац", "пристро", "ремонт", "открыл", "открыт", "основан", "предполож", "вероят", "считает", "возможно"} {
			if strings.Contains(low, bad) {
				continue paragraphLoop
			}
		}
		// One complete statement only. The address need not occur
		// again inside that same sentence; no joining of prose.
		statements := []string{p}
		for _, c := range unifiedClauses(p) {
			if c != p && strings.HasSuffix(c, ".") {
				statements = append(statements, c)
			}
		}
		for _, statement := range statements {
			for field, regex := range scopedClausePattern {
				if !unifiedFieldRequested(req, field) || len(structured[field]) != 0 {
					continue
				}
				m := regex.FindStringSubmatch(statement)
				if len(m) != 2 {
					continue
				}
				v, _, yes := unifiedMoscowRecordValue(field, m[1])
				if !yes {
					continue
				}
				if old := found[field]; old != "" && normalizeEvidence(v) != normalizeEvidence(old) {
					conflict[field] = true
				} else {
					found[field] = v
				}
			}
		}
	}
	out := map[string][]citymap.Fact{}
	for field, value := range found {
		if conflict[field] {
			continue
		}
		// Literal observation only, expanded projection unless later
		// independently corroborated. Do not persist body text.
		out[field] = []citymap.Fact{(citymap.Fact{Value: value, Source: source, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: "source_expanded_literal"}).WithProvenance(false)}
	}
	return out
}
