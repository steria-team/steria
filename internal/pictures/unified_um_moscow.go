package pictures

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// Only official individual-building pages in the reviewed government
// catalogue. Collection/search, places, tours, heterogeneous pages, URL
// parameters, fragments, encoded path separators and redirects are not read.
var umHousePath = regexp.MustCompile(`^/houses/[a-z0-9]+(?:[-_][a-z0-9]+)*/$`)

func unifiedSourcePathAllowed(u *url.URL) bool {
	if u == nil {
		return false
	}
	if strings.ToLower(u.Hostname()) != "um.mos.ru" {
		return true
	}
	return u.Scheme == "https" && u.User == nil && u.Port() == "" && u.RawQuery == "" && u.Fragment == "" && !u.ForceQuery && u.EscapedPath() == u.Path && umHousePath.MatchString(u.Path)
}

// The reviewed official host emits exactly "Allow: *" (without a leading
// slash). Treat this *allow-all* path as "/" for this publisher alone,
// retaining every specific Disallow, agent and content-policy signal. Do
// not normalize malformed disallow patterns or any other host's policy.
func unifiedRobotsForHost(host, raw string) string {
	if !strings.EqualFold(host, "um.mos.ru") {
		return raw
	}
	lines := strings.Split(raw, "\n")
	for i, line := range lines {
		directive, _, _ := strings.Cut(line, "#")
		key, value, ok := strings.Cut(directive, ":")
		if ok && strings.EqualFold(strings.TrimSpace(key), "allow") && strings.TrimSpace(value) == "*" {
			lines[i] = "Allow: /"
		}
	}
	return strings.Join(lines, "\n")
}

var umJSONLD = regexp.MustCompile(`(?is)<script\b[^>]*\btype\s*=\s*["']application/ld\+json["'][^>]*>(.*?)</script\s*>`)
var umQualifiedCentury = regexp.MustCompile(`(?i)^(?:xvi|xvii|xviii|xix|xx|xxi)(?:\s*[-–—]\s*(?:xvi|xvii|xviii|xix|xx|xxi))?\s*вв?\.?$`)

type umBuildingRecord struct {
	Context string `json:"@context"`
	Type    string `json:"@type"`
	Name    string `json:"name"`
	Address struct {
		Type    string `json:"@type"`
		Street  string `json:"streetAddress"`
		City    string `json:"addressLocality"`
		Country string `json:"addressCountry"`
	} `json:"address"`
	Geo struct {
		Type string   `json:"@type"`
		Lat  *float64 `json:"latitude"`
		Lon  *float64 `json:"longitude"`
	} `json:"geo"`
	Properties []struct {
		Type  string `json:"@type"`
		Name  string `json:"name"`
		Value string `json:"value"`
	} `json:"additionalProperty"`
}

// JSON-LD is untrusted page data. No remote context or script is executed.
// Reject repeated keys rather than silently accepting the last competing
// identity/value. Bound depth/tokens and require one complete object.
func uniqueUMJSON(raw []byte) bool {
	if len(raw) == 0 || len(raw) > 48<<10 {
		return false
	}
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	tokens := 0
	var visit func(int) bool
	visit = func(depth int) bool {
		tokens++
		if depth > 16 || tokens > 2048 {
			return false
		}
		tok, err := d.Token()
		if err != nil {
			return false
		}
		v, compound := tok.(json.Delim)
		if !compound {
			return true
		}
		switch v {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				key, e := d.Token()
				k, ok := key.(string)
				if e != nil || !ok || seen[k] {
					return false
				}
				seen[k] = true
				tokens++
				if !visit(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim('}')
		case '[':
			for d.More() {
				if !visit(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim(']')
		}
		return false
	}
	if !visit(0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}

func umMoscowAddress(raw string) (moscowAddress, bool) {
	// A reviewed official district label can precede the typed address;
	// it cannot substitute for/approximate any street/number/component.
	raw = strings.TrimSpace(raw)
	for _, prefix := range []string{"цао,", "центральный административный округ,"} {
		if strings.HasPrefix(strings.ToLower(raw), prefix) {
			raw = strings.TrimSpace(raw[len(prefix):])
			break
		}
	}
	a, _, ok := unifiedMoscowRecordAddress(raw)
	return a, ok
}

func unifiedUMMoscowIdentity(req citymap.ResearchRequest, sourceURL, page string) (*umBuildingRecord, citymap.Source, bool) {
	u, ok := safeRetrievalURL(sourceURL)
	if !ok || !strings.EqualFold(u.Hostname(), "um.mos.ru") || !unifiedSourcePathAllowed(u) ||
		req.City != "msk" || req.Scope != "building" || req.UnifiedContainsPoint == nil ||
		!unifiedPageAllowed(page) || !strings.Contains(strings.ToLower(page), "creative commons attribution 3.0") {
		return nil, citymap.Source{}, false
	}
	target, _, ok := unifiedMoscowRecordAddress(req.Address)
	if !ok {
		return nil, citymap.Source{}, false
	}
	// Only the publisher's one explicit LandmarksOrHistoricalBuildings
	// object, never related cards, breadcrumb list, article prose or photos.
	records := []umBuildingRecord{}
	for _, match := range umJSONLD.FindAllStringSubmatch(page, -1) {
		raw := []byte(match[1])
		if !uniqueUMJSON(raw) {
			if bytes.Contains(raw, []byte("LandmarksOrHistoricalBuildings")) {
				return nil, citymap.Source{}, false
			}
			continue
		}
		var rec umBuildingRecord
		if json.Unmarshal(raw, &rec) != nil {
			if bytes.Contains(raw, []byte("LandmarksOrHistoricalBuildings")) {
				return nil, citymap.Source{}, false
			}
			continue
		}
		if rec.Type != "LandmarksOrHistoricalBuildings" {
			continue
		}
		records = append(records, rec)
	}
	if len(records) != 1 {
		return nil, citymap.Source{}, false
	}
	rec := records[0]
	if rec.Context != "https://schema.org" || !unifiedRecordPhysical(rec.Name) || rec.Address.Type != "PostalAddress" ||
		!unifiedRecordCity(rec.Address.City) || (rec.Address.Country != "Россия" && rec.Address.Country != "RU") ||
		rec.Geo.Type != "GeoCoordinates" || rec.Geo.Lat == nil || rec.Geo.Lon == nil || len(rec.Properties) > 32 {
		return nil, citymap.Source{}, false
	}
	addr, addrOK := umMoscowAddress(rec.Address.Street)
	if !addrOK || addr != target {
		return nil, citymap.Source{}, false
	}
	lat, lon := *rec.Geo.Lat, *rec.Geo.Lon
	if math.IsNaN(lat) || math.IsNaN(lon) || math.IsInf(lat, 0) || math.IsInf(lon, 0) || !req.UnifiedContainsPoint(lon, lat) {
		return nil, citymap.Source{}, false
	}
	// Fingerprint only the parsed factual record (no article prose or images).
	// Retain a stable evidence identifier rather than raw response content.
	recordBytes, err := json.Marshal(rec)
	if err != nil {
		return nil, citymap.Source{}, false
	}
	recordHash := sha256.Sum256(recordBytes)
	source := citymap.Source{URL: u.String(), Title: "Узнай Москву (Правительство Москвы)", SourceID: "um-jsonld-sha256:" + hex.EncodeToString(recordHash[:]), Match: "exact_public_building", License: "CC BY 3.0", LicenseURL: "https://creativecommons.org/licenses/by/3.0/"}
	return &rec, source, true
}

func unifiedUMMoscowClaims(req citymap.ResearchRequest, sourceURL, page string) map[string][]citymap.Fact {
	rec, source, ok := unifiedUMMoscowIdentity(req, sourceURL, page)
	if !ok {
		return nil
	}
	makeFact := func(value, precision string) citymap.Fact {
		return citymap.Fact{Value: value, Source: source, CheckedAt: time.Now().UTC().Format(time.RFC3339), Precision: precision}.WithProvenance(false)
	}
	claims := map[string][]citymap.Fact{}
	styles := []string{}
	seenStyle := map[string]bool{}
	for _, p := range rec.Properties {
		if p.Type != "PropertyValue" {
			continue
		}
		field := ""
		switch normalizeEvidence(p.Name) {
		case "архитектурный стиль", "стиль здания":
			field = "style"
		case "годы постройки", "год постройки", "год строительства", "период строительства":
			field = "years"
		// Unqualified architect/person links and "Архитекторы" may refer
		// to later reconstruction/interior designers. Don't infer a role.
		case "архитектор здания", "первоначальный архитектор":
			field = "architect"
		case "назначение здания", "текущее назначение здания":
			field = "purpose"
		case "первоначальное назначение", "первоначальное назначение здания":
			field = "original_purpose"
		}
		if field == "" || !unifiedFieldRequested(req, field) || unifiedNegativeClaim.MatchString(normalizeEvidence(p.Value)) {
			continue
		}
		value, precision, ok := unifiedMoscowRecordValue(field, p.Value)
		// A source may explicitly report only a broad century range. Keep
		// that literal period in expanded mode, never invent a year.
		if !ok && field == "years" && umQualifiedCentury.MatchString(strings.TrimSpace(p.Value)) {
			value, precision, ok = strings.TrimSpace(p.Value), "source_qualified_period", true
		}
		if !ok {
			continue
		}
		if field == "style" {
			key := normalizeEvidence(value)
			if !seenStyle[key] {
				seenStyle[key] = true
				styles = append(styles, value)
			}
			continue
		}
		claims[field] = append(claims[field], makeFact(value, precision))
	}
	// A publisher's structured set of two architectural styles is one
	// explicitly mixed description, not a competition or invented blend.
	// Separate publishers may still independently disagree in projection.
	if len(styles) > 0 {
		if value := safeSnippetText(strings.Join(styles, "; "), 120); value != "" {
			claims["style"] = []citymap.Fact{makeFact(value, "source_structured_record")}
		}
	}
	return claims
}
