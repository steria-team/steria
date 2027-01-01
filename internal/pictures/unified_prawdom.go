package pictures

import (
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

// prawdom.ru is a directory of houses that volunteers fill in. Its robots.txt
// allows /dom.php, and every page says that the data "могут быть без
// ограничений использованы как справочные". The owner added it on 1 January
// 2027 as an unverified source: only for Moscow, only the construction year of
// the page's own passport, only for the exact address in its heading.
const prawdomHost = "prawdom.ru"

const prawdomTitle = "Правдом, непроверенный источник (данные вносят добровольцы)"

const prawdomPermission = "могут быть без ограничений использованы как справочные"

var (
	prawdomTarget   = regexp.MustCompile(`^https://prawdom\.ru(?::443)?/dom\.php\?hm=([^&#]{3,300})$`)
	prawdomHouse    = regexp.MustCompile(`^[a-z0-9-]{1,60}_[0-9][0-9а-яёА-ЯЁ/ ,.-]{0,30}$`)
	prawdomLostK    = regexp.MustCompile(`([ ,0-9])\x{FFFD}\.`)
	prawdomSpaces   = regexp.MustCompile(` {2,}`)
	prawdomName     = regexp.MustCompile(`(?i)^(.+?)(?:\s+(?:москва|мытищи московская|мытищи))*\s+паспорт (?:многоквартирного )?(?:здания|дома)`)
	prawdomHeading  = regexp.MustCompile(`(?i)<h1\b[^>]*>([^<]*)</h1>`)
	prawdomDistrict = regexp.MustCompile(`\s*\([^()]*\)\s*$`)
	prawdomPassport = regexp.MustCompile(`(?is)<h2\b[^>]*>\s*паспорт (?:здания|дома)[^<]*</h2>\s*<ul\b[^>]*>(.*?)</ul>`)
	prawdomYear     = regexp.MustCompile(`(?i)<li>\s*дата \(год\) постройки\s*-\s*([0-9]{4})\s*,?\s*</li>`)
	prawdomYearMore = regexp.MustCompile(`(?i)год постройки\s*:\s*([0-9]{4})`)
	prawdomNumbers  = regexp.MustCompile(`(?is)<div id="Spisok-dom">(.*?)</div>`)
	prawdomNumber   = regexp.MustCompile(`(?is)<a\b[^>]*\bhref="dom\.php\?hm=[^"]*"[^>]*>(.*?)</a>`)
	prawdomTags     = regexp.MustCompile(`<[^>]*>|&#[0-9]+;`)
	prawdomNoindex  = regexp.MustCompile(`(?i)</?noindex>`)
)

// windows-1251 from 0x80 to 0xBF; the letters after it go in order.
var cp1251Middle = []rune("ЂЃ‚ѓ„…†‡€‰Љ‹ЊЌЋЏђ‘’“”•–—�™љ›њќћџ ЎўЈ¤Ґ¦§Ё©Є«¬-®Ї°±Ііґµ¶·ё№є»јЅѕї")

func decodeCP1251(b []byte) string {
	var out strings.Builder
	for _, c := range b {
		switch {
		case c < 0x80:
			out.WriteByte(c)
		case c < 0xC0:
			out.WriteRune(cp1251Middle[c-0x80])
		default:
			out.WriteRune('А' + rune(c-0xC0))
		}
	}
	return out.String()
}

func isPrawdom(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && strings.EqualFold(u.Hostname(), prawdomHost)
}

// prawdomURL gives the site's own address of a house page. The address is in
// windows-1251, and search engines return it broken: "стр" comes as three
// replacement characters and "к" as one. A wrong guess is harmless, because
// the heading of the opened page must have the exact address. The letters of the
// wanted house ("19А", "корпус В") are lost too, so they are given here.
func prawdomURL(raw string, letters ...string) (*url.URL, bool) {
	m := prawdomTarget.FindStringSubmatch(raw)
	if m == nil {
		return nil, false
	}
	id, e := url.QueryUnescape(m[1])
	if e != nil {
		return nil, false
	}
	if !utf8.ValidString(id) {
		id = decodeCP1251([]byte(id))
	}
	id = strings.ReplaceAll(id, "\uFFFD\uFFFD\uFFFD", "стр")
	id = prawdomLostK.ReplaceAllString(id, "${1}к.")
	if strings.Count(id, "\uFFFD") == len(letters) {
		for _, letter := range letters {
			id = strings.Replace(id, "\uFFFD", letter, 1)
		}
	}
	if !prawdomHouse.MatchString(id) {
		return nil, false
	}
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for _, r := range id {
		c := byte(r)
		switch {
		case r == 'ё':
			c = 0xB8
		case r == 'Ё':
			c = 0xA8
		case r >= 'А' && r <= 'я':
			c = byte(r-'А') + 0xC0
		}
		if r < 0x80 && !strings.ContainsRune("/ ,", r) {
			b.WriteByte(c)
		} else {
			b.Write([]byte{'%', hex[c>>4], hex[c&15]})
		}
	}
	target := "https://" + prawdomHost + "/dom.php?hm=" + b.String()
	if !houses.PrawdomPage(target) {
		return nil, false
	}
	u, e := url.Parse(target)
	return u, e == nil
}

// prawdomLetters are the letters of the wanted house number in their order.
func prawdomLetters(req citymap.ResearchRequest) []string {
	a, _, ok := townRecordAddress(req.City, req.Address)
	if !ok || strings.HasPrefix(a.house, "вл") {
		return nil
	}
	var out []string
	for _, r := range strings.ToUpper(a.house + a.part) {
		if r >= 'А' && r <= 'Я' {
			out = append(out, string(r))
		}
	}
	return out
}

// prawdomSearchTitle is the title without "Паспорт здания", which the journal
// would take for a private document.
func prawdomSearchTitle(title string) string {
	if m := prawdomName.FindStringSubmatch(title); m != nil {
		return prawdomSpaces.ReplaceAllString(m[1], " ")
	}
	return title
}

// prawdomTitleConflict saves a page read when the title names another house.
func prawdomTitleConflict(req citymap.ResearchRequest, title string) bool {
	target, _, ok := unifiedMoscowRecordAddress(req.Address)
	found, _, parsed := townRecordAddress(req.City, prawdomSearchTitle(title))
	return ok && parsed && found != target && !cornerNumber(target, found)
}

func prawdomPageAllowed(page string) bool {
	// <noindex> only hides the footer from a search index.
	return unifiedPageAllowed(prawdomNoindex.ReplaceAllString(page, "")) && strings.Contains(page, prawdomPermission)
}

func prawdomClaims(req citymap.ResearchRequest, target, page string) map[string][]citymap.Fact {
	none := map[string][]citymap.Fact{}
	if moscowCatalogueTown(req.City) == "" || req.Scope != "building" || !unifiedFieldRequested(req, "years") || !houses.PrawdomPage(target) || !prawdomPageAllowed(page) {
		return none
	}
	headings, passports := prawdomHeading.FindAllStringSubmatch(page, -1), prawdomPassport.FindAllStringSubmatch(page, -1)
	if len(headings) != 1 || len(passports) != 1 {
		return none
	}
	found, city, ok := townRecordAddress(req.City, prawdomDistrict.ReplaceAllString(headings[0][1], ""))
	if !ok || !city {
		return none
	}
	// The page lists the other houses of the street, "9 стр.1" among them.
	var others []moscowAddress
	if list := prawdomNumbers.FindStringSubmatch(page); list != nil {
		for _, a := range prawdomNumber.FindAllStringSubmatch(list[1], -1) {
			if house, kind, part, n := researchHouseAt(researchAddressWords(prawdomTags.ReplaceAllString(a[1], " "))); n > 0 {
				others = append(others, moscowAddress{found.street, house, kind, part})
			}
		}
	}
	if !exactOrCornerAddress(req, found, others) {
		return none
	}
	years := prawdomYear.FindAllStringSubmatch(passports[0][1], -1)
	if len(years) != 1 {
		return none
	}
	for _, more := range prawdomYearMore.FindAllStringSubmatch(page, -1) {
		if more[1] != years[0][1] {
			return none // the page disagrees with itself
		}
	}
	value, _, ok := unifiedMoscowRecordValue("years", years[0][1])
	// Housing registers write 1917 for "before the revolution, year unknown".
	if !ok || value == "1917" {
		return none
	}
	return map[string][]citymap.Fact{"years": {citymap.Fact{Value: value, Source: citymap.Source{URL: target, Title: prawdomTitle, Match: "exact_public_building"}, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: "volunteer_directory"}.WithProvenance(false)}}
}
