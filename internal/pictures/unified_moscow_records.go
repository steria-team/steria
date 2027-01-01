package pictures

import (
	"html"
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// Reviewed record formats only. A table is one bounded record, not a bag of
// neighboring paragraphs. No new host, query string, PDF, redirect or media
// rights are authorized by this parser. Unknown/mixed records fail closed.
var (
	unifiedRecordComments = regexp.MustCompile(`(?is)<!--.*?-->`)
	unifiedRecordTable    = regexp.MustCompile(`(?is)<table\b([^>]*)>(.*?)</table\s*>`)
	unifiedNestedTable    = regexp.MustCompile(`(?i)<table\b`)
	unifiedRecordRow      = regexp.MustCompile(`(?is)<tr\b([^>]*)>(.*?)</tr\s*>`)
	unifiedRecordCell     = regexp.MustCompile(`(?is)<(th|td)\b([^>]*)>(.*?)</(th|td)\s*>`)
	unifiedRecordCaption  = regexp.MustCompile(`(?is)<caption\b[^>]*>(.*?)</caption\s*>`)
	unifiedRecordSup      = regexp.MustCompile(`(?is)<sup\b[^>]*>.*?</sup\s*>`)
	unifiedRecordClass    = regexp.MustCompile(`(?i)\bclass\s*=\s*["']([^"']*)["']`)
	unifiedRecordHidden   = regexp.MustCompile(`(?i)(?:\bhidden(?:\s|=|$)|aria-hidden\s*=\s*["']true|display\s*:\s*none|visibility\s*:\s*hidden)`)
	unifiedWikiYear       = regexp.MustCompile(`^([0-9]{4})(?:\s*[-–—]\s*([0-9]{4}))?(?:\s*(?:гг?\.?|год|года|годы))?$`)
	unifiedPeriod         = regexp.MustCompile(`(?i)^(?:(?:около|примерно|до|после)\s+[0-9]{4}(?:\s*(?:г\.?|года))?|[0-9]{4}[-–—]е(?:\s*годы)?|(?:начало|середина|конец|первая половина|вторая половина)\s+(?:xv|xvi|xvii|xviii|xix|xx|xxi)\s*(?:в\.?|века))$`)
)

func unifiedRecordText(raw string) string {
	raw = unifiedRecordSup.ReplaceAllString(raw, " ")
	raw = scripts.ReplaceAllString(raw, " ")
	raw = unifiedRecordBoundary.ReplaceAllString(raw, " ")
	return strings.Join(strings.Fields(html.UnescapeString(raw)), " ")
}

func unifiedWikiInfobox(attrs string) bool {
	m := unifiedRecordClass.FindStringSubmatch(attrs)
	if m == nil {
		return false
	}
	for _, c := range strings.Fields(strings.ToLower(m[1])) {
		if c == "infobox" || c == "infobox-v2" || c == "infobox-v3" || c == "infobox_v2" {
			return true
		}
	}
	return false
}

// The complete cell must be a single exact typed address. In particular,
// a second address, different house suffix, корпус/строение mismatch,
// surrounding geography, room or parcel is not the selected building.
func unifiedMoscowRecordAddress(raw string) (moscowAddress, bool, bool) {
	raw = strings.TrimSpace(raw)
	city := false
	for _, prefix := range []string{"россия, город москва,", "россия, москва,", "россия, г. москва,", "россия, г москва,", "г. москва,", "г.москва,", "г москва,", "город москва,", "москва г.,", "москва,"} {
		if strings.HasPrefix(strings.ToLower(raw), prefix) {
			raw = strings.TrimSpace(raw[len(prefix):])
			city = true
			break
		}
	}
	for _, suffix := range []string{", москва, россия", ", г. москва", ", г москва", ", москва г.", ", москва"} {
		if strings.HasSuffix(strings.ToLower(raw), suffix) {
			raw = strings.TrimSpace(raw[:len(raw)-len(suffix)])
			city = true
			break
		}
	}
	a, ok := parseResearchRussianAddress(raw)
	return a, city, ok
}

func unifiedRecordCity(raw string) bool {
	switch normalizeEvidence(raw) {
	case "москва", "г москва", "город москва", "москва россия", "россия москва":
		return true
	}
	return false
}

func unifiedRecordPhysical(label string) bool {
	n := normalizeEvidence(label)
	if n == "" {
		return false
	}
	for _, bad := range []string{"ансамбл", "комплекс", "группа зданий", "усадьбы и", "квартал", "жилые дома", "несколько зданий", "башни", "корпуса", "павильоны", "учреждение", "организация", "компания", "территория", "участок", "помещение"} {
		if strings.Contains(n, bad) {
			return false
		}
	}
	for _, word := range []string{"дом", "особняк", "здание", "корпус", "дворец", "башня", "собор", "храм", "церковь", "павильон", "кинотеатр"} {
		if phraseContains(n, word) {
			return true
		}
	}
	return false
}

func unifiedMoscowRecordValue(field, raw string) (value, precision string, ok bool) {
	raw = safeSnippetText(raw, 120)
	if raw == "" || field != "years" && unifiedContact.MatchString(raw) || privateEvidence.MatchString(raw) {
		return "", "", false
	}
	low := strings.ToLower(raw)
	for _, bad := range []string{"неизвест", "не установлен", "не определ", "не доказ", "предполож", "вероят", "реконструк", "реставрац", "перестрой", "ремонт", "проектируем", "будет построен", "открыт", "основан", "модерниз", "unknown", "renovat", "opening"} {
		if strings.Contains(low, bad) {
			return "", "", false
		}
	}
	precision = "source_structured_record"
	switch field {
	case "years":
		m := unifiedWikiYear.FindStringSubmatch(low)
		if m != nil {
			now := time.Now().Format("2006")
			if m[1] < "1000" || m[1] > now || m[2] != "" && (m[2] < m[1] || m[2] > now) {
				return "", "", false
			}
			if m[2] == "" {
				return m[1], precision, true
			}
			return m[1] + "–" + m[2], precision, true
		}
		// Explicit approximate construction periods are preserved literally,
		// only in expanded view. Never manufacture a single exact year.
		if unifiedPeriod.MatchString(low) {
			for _, y := range regexp.MustCompile(`[0-9]{4}`).FindAllString(low, -1) {
				if y < "1000" || y > time.Now().Format("2006") {
					return "", "", false
				}
			}
			return raw, "source_qualified_period", true
		}
	case "architect", "style":
		if strings.ContainsAny(raw, "0123456789;!?") || strings.Contains(low, "unknown") {
			return "", "", false
		}
		return raw, precision, true
	case "purpose", "original_purpose":
		if _, yes := cityPurposeCategories[cleanFeatureText(raw)]; yes {
			// A structured source names the building use explicitly. Keep its
			// literal wording (e.g. office building, not an office tenant).
			return raw, precision, true
		}
		// Expanded may retain a literal short category explicitly labelled
		// as this building use. No organization/tenant or inferred purpose.
		n := normalizeEvidence(raw)
		for _, bad := range []string{"аренд", "продаж", "компания", "организац", "комплекс", "помещение", "площадь", "контакт", "владел", "собственник"} {
			if strings.Contains(n, bad) {
				return "", "", false
			}
		}
		if safeSnippetText(raw, 80) != "" && !strings.ContainsAny(raw, "0123456789;!?") {
			for _, category := range []string{"жилой", "жилое", "деловое", "конференц", "культурн", "общественн", "административн", "производственн", "медицинск", "образовательн", "музей", "теат", "кинотеатр", "офис", "торгов", "склад", "гостиниц"} {
				if strings.Contains(n, category) {
					return raw, "source_expanded_literal", true
				}
			}
		}
	}
	return "", "", false
}

// Scope comes from the exact admitted footprint + the selected source's
// complete labelled record. A single publisher is still unverified (AI-found);
// no model-generated paraphrase or second URL counts as independent review.
func unifiedMoscowRecordClaims(req citymap.ResearchRequest, sourceURL, page string) map[string][]citymap.Fact {
	if moscowCatalogueTown(req.City) == "" || req.Scope != "building" || !unifiedPageAllowed(page) {
		return nil
	}
	target, _, targetOK := unifiedMoscowRecordAddress(req.Address)
	u, ok := safeRetrievalURL(sourceURL)
	if !targetOK || !ok {
		return nil
	}
	host := strings.ToLower(u.Hostname())
	wiki := host == "ru.wikipedia.org" && strings.HasPrefix(u.Path, "/wiki/") && !strings.Contains(strings.TrimPrefix(u.Path, "/wiki/"), ":")
	official := host == "www.mos.ru" && req.City == "msk"
	if !wiki && !official {
		return nil
	}
	var matches []map[string][]citymap.Fact
	page = unifiedRecordComments.ReplaceAllString(scripts.ReplaceAllString(page, " "), " ")
	for _, table := range unifiedRecordTable.FindAllStringSubmatch(page, -1) {
		if strings.Contains(table[2], reviewedGap) || unifiedRecordHidden.MatchString(table[1]) || unifiedNestedTable.MatchString(table[2]) || wiki && !unifiedWikiInfobox(table[1]) || len(table[2]) > 48<<10 {
			continue
		}
		rows := map[string][]string{}
		var titles []string
		invalid := false
		if title := unifiedRecordCaption.FindStringSubmatch(table[2]); title != nil {
			titles = append(titles, unifiedRecordText(title[1]))
		}
		for _, row := range unifiedRecordRow.FindAllStringSubmatch(table[2], -1) {
			if unifiedRecordHidden.MatchString(row[1]) {
				invalid = true
				break
			}
			cells := unifiedRecordCell.FindAllStringSubmatch(row[2], -1)
			if len(cells) == 1 && strings.EqualFold(cells[0][1], cells[0][4]) && strings.HasPrefix(strings.ToLower(strings.TrimSpace(row[2])), "<th") {
				// Only explicit caption or first physical title may bind a record;
				// subsequent one-cell section headers cannot change identity.
				if len(rows) == 0 && len(titles) == 0 {
					titles = append(titles, unifiedRecordText(cells[0][3]))
				}
				continue
			}
			if len(cells) != 2 {
				continue
			}
			if !strings.EqualFold(cells[0][1], cells[0][4]) || !strings.EqualFold(cells[1][1], cells[1][4]) || unifiedRecordHidden.MatchString(cells[0][2]) || unifiedRecordHidden.MatchString(cells[1][2]) {
				invalid = true
				break
			}
			key := normalizeEvidence(unifiedRecordText(cells[0][3]))
			val := unifiedRecordText(cells[1][3])
			if key != "" && val != "" {
				rows[key] = append(rows[key], val)
			}
		}
		if invalid || len(rows) == 0 || len(rows) > 80 {
			continue
		}
		cityOK, addrOK, scopeOK := false, false, false
		addressCount := 0
		for _, k := range []string{"город", "населенный пункт", "населённый пункт"} {
			for _, v := range rows[k] {
				if !townRecordCity(req.City, v) {
					invalid = true
				}
				cityOK = cityOK || townRecordCity(req.City, v)
			}
		}
		for _, k := range []string{"адрес", "адрес здания", "местоположение", "расположение"} {
			for _, v := range rows[k] {
				if townRecordCity(req.City, v) {
					cityOK = true
					continue
				}
				a, containsCity, yes := townRecordAddress(req.City, v)
				if !yes || a != target {
					invalid = true
					continue
				}
				addressCount++
				cityOK = cityOK || containsCity
				addrOK = true
			}
		}
		for _, k := range []string{"наименование здания", "тип здания", "тип", "объект"} {
			for _, val := range rows[k] {
				titles = append(titles, val)
			}
		}
		// A named individual building is required. An organization page,
		// complex, ensemble or unnamed adjacent table never qualifies.
		for _, v := range titles {
			for _, bad := range []string{"комплекс", "ансамбл", "группа зданий", "группа домов", "несколько зданий", "жилые дома", "территория", "участок", "помещение", "корпуса", "башни"} {
				if strings.Contains(normalizeEvidence(v), bad) {
					invalid = true
				}
			}
			scopeOK = scopeOK || unifiedRecordPhysical(v)
		}
		if invalid || !cityOK || !addrOK || !scopeOK || addressCount != 1 {
			continue
		}
		if official && len(rows["адрес здания"]) == 0 && len(rows["наименование здания"]) == 0 && len(rows["тип здания"]) == 0 {
			continue
		}
		fields := map[string][]string{
			"years":            {"год постройки", "год строительства", "период строительства", "строительство"},
			"architect":        {"архитектор", "архитектор здания", "первоначальный архитектор"},
			"style":            {"архитектурный стиль", "стиль здания"},
			"purpose":          {"назначение здания", "текущее назначение здания"},
			"original_purpose": {"первоначальное назначение здания", "первоначальное назначение"},
		}
		claims := map[string][]citymap.Fact{}
		for field, labels := range fields {
			if !unifiedFieldRequested(req, field) {
				continue
			}
			for _, label := range labels {
				for _, raw := range rows[label] {
					v, precision, yes := unifiedMoscowRecordValue(field, raw)
					if !yes {
						continue
					}
					source := citymap.Source{URL: u.String(), Match: "exact_public_building", Title: "Википедия", License: "CC BY-SA 4.0", LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/"}
					if official {
						source.Title = "Правительство Москвы"
						source.License = "CC BY 4.0"
						source.LicenseURL = "https://creativecommons.org/licenses/by/4.0/"
					}
					fact := citymap.Fact{Value: v, Source: source, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: precision}.WithProvenance(false)
					claims[field] = append(claims[field], fact)
				}
			}
		}
		// Count *every* qualifying identity record, even an empty one. A
		// second record with the same address can describe a different phase.
		matches = append(matches, claims)
	}
	if len(matches) != 1 {
		return nil
	}
	return matches[0]
}
