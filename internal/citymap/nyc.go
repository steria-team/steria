package citymap

import (
	"fmt"
	"os"
	"regexp"
	"strings"
	"unicode"
)

const (
	NYCCityID       = "nyc"
	nycGeometryURL  = "https://data.cityofnewyork.us/d/5zhs-2jue"
	nycLandmarksURL = "https://data.cityofnewyork.us/d/gpmc-yuvp"
	nycAddressURL   = "https://data.cityofnewyork.us/d/uf93-f8nk"
	nycTermsURL     = "https://data.cityofnewyork.us/stories/s/Terms-of-Use/k9k7-3cje"
	nycTerms        = "NYC Open Data Terms of Use"
	nycGeometryName = "NYC Open Data · OTI"
	nycGeometryTime = "2026-12-29T00:39:19Z"
	nycLandmarkTime = "2026-12-03T16:40:24Z"
	nycAddressTime  = "2026-07-07T08:10:05Z"
)

// NYC drawings are opt-in at deployment, not automatically enabled by the
// geometry pack or by the global ordinary illustration configuration.
func NYCPaidDrawingsEnabled() bool { return os.Getenv("MAP_NYC_PAID_DRAWINGS_ENABLED") == "true" }

func nycSource(id string) Source {
	return Source{URL: nycGeometryURL, Title: "NYC Office of Technology and Innovation (OTI)",
		SourceID: strings.TrimPrefix(id, "nyc-oti-"), Match: "building_footprint",
		License: nycTerms, LicenseURL: nycTermsURL, Snapshot: nycGeometryTime}
}

var nycNumeric = regexp.MustCompile("^[0-9]+$")
var nycLPCID = regexp.MustCompile("^BIN:1[0-8][0-9]{5};BBL:1[0-9]{9}$")
var nycLPCRowID = regexp.MustCompile("^ROW:[0-9a-f]{64};BBL:1[0-9]{9}$")
var nycOrdinal = regexp.MustCompile("^([0-9]+)(st|nd|rd|th)$")
var nycHouse = regexp.MustCompile("^[0-9]+[a-z]?$")

// The historical map is not an OSM-derived pack. Validate the independent
// immutable NYC source against its own ID namespace and provenance. Preserve
// only the narrow source-reported fields created by the reviewed importer.
func validateNYCFeature(city City, f *Feature) error {
	id, ok := strings.CutPrefix(f.ID, "nyc-oti-")
	if !ok || !nycNumeric.MatchString(id) || !validID.MatchString(f.ID) ||
		f.Type != "Feature" || f.Properties.Source != nycGeometryName || f.Properties.SourceURL != nycGeometryURL ||
		(f.Geometry.Type != "Polygon" && f.Geometry.Type != "MultiPolygon") ||
		f.Properties.SiteIdentity != nil || len(f.Properties.SiteReported) != 0 || f.Properties.SiteScope != "" || f.Properties.LegacyID != "" {
		return fmt.Errorf("invalid NYC feature identity %s", f.ID)
	}
	if err := f.prepare(); err != nil {
		return fmt.Errorf("invalid NYC geometry %s: %w", f.ID, err)
	}
	if !city.Bounds.intersects(f.box) {
		return fmt.Errorf("NYC feature outside city bounds %s", f.ID)
	}
	if !safeMetroLabel(f.Properties.Name, 300) || !safeMetroLabel(f.Properties.Address, 300) || len(f.Properties.Aliases) > 250 {
		return fmt.Errorf("invalid NYC label %s", f.ID)
	}
	for _, a := range f.Properties.Aliases {
		if !safeMetroLabel(a, 300) || !nycExactAddress(a) {
			return fmt.Errorf("invalid NYC address alias %s", f.ID)
		}
	}
	for field, fact := range f.Properties.Reported {
		if !safeMetroLabel(fact.Value, 300) || strings.TrimSpace(fact.Value) == "" || fact.Confidence != "source_reported" ||
			fact.Verified == nil || *fact.Verified || fact.Evidence != "source_dataset" ||
			fact.Source.License != nycTerms || fact.Source.LicenseURL != nycTermsURL || !safeMetroLabel(fact.Precision, 80) {
			return fmt.Errorf("invalid NYC sourced fact %s/%s", f.ID, field)
		}
		src := fact.Source
		switch src.URL {
		case nycLandmarksURL:
			if src.Title != "NYC Landmarks Preservation Commission (LPC)" || src.Snapshot != nycLandmarkTime ||
				!validNYCLPCSourceID(src) {
				return fmt.Errorf("invalid LPC source %s", f.ID)
			}
			switch field {
			case "name", "address", "historical_address", "architect", "years", "style", "original_purpose", "historical_secondary_use":
			default:
				return fmt.Errorf("unsupported LPC field %s", field)
			}
		case nycAddressURL:
			if field != "address" || src.Title != "NYC OTI AddressPoint" || src.Snapshot != nycAddressTime ||
				src.Match != "unique_bin_and_containment" || !nycNumeric.MatchString(src.SourceID) || !nycExactAddress(fact.Value) {
				return fmt.Errorf("invalid OTI address fact %s", f.ID)
			}
		case nycGeometryURL:
			if field != "name" || src.Title != "NYC Office of Technology and Innovation (OTI)" ||
				src.Snapshot != nycGeometryTime || src.SourceID != id || src.Match != "building_footprint" {
				return fmt.Errorf("invalid OTI name fact %s", f.ID)
			}
		default:
			return fmt.Errorf("unknown NYC source %s", f.ID)
		}
	}
	// Canonical labels must correspond to explicit source facts, not arbitrary
	// model output. The imported historic address may be distinct from current.
	for k, text := range map[string]string{"name": f.Properties.Name, "address": f.Properties.Address} {
		if text != "" && f.Properties.Reported[k].Value != text {
			return fmt.Errorf("NYC label lacks matching source %s/%s", f.ID, k)
		}
	}
	if f.Properties.HasInfo != nycHasLPC(f) {
		return fmt.Errorf("NYC historic status has no exact LPC claim %s", f.ID)
	}
	return nil
}

func validNYCLPCSourceID(src Source) bool {
	if strings.Contains(src.SourceID, "BBL:1000000000") {
		return false
	}
	switch src.Match {
	case "bin_bbl_geometry":
		return nycLPCID.MatchString(src.SourceID) && !strings.HasPrefix(src.SourceID, "BIN:1000000;")
	case "exact_address_bbl_geometry":
		return nycLPCRowID.MatchString(src.SourceID)
	default:
		return false
	}
}

func nycHasLPC(f *Feature) bool {
	for _, fact := range f.Properties.Reported {
		if fact.Source.URL == nycLandmarksURL {
			return true
		}
	}
	return false
}

var nycStreetWords = map[string]string{
	"avenue": "ave", "street": "st", "place": "pl", "road": "rd", "drive": "dr",
	"boulevard": "blvd", "lane": "ln", "court": "ct", "terrace": "ter", "square": "sq", "parkway": "pkwy",
	"west": "w", "east": "e", "north": "n", "south": "s",
	"first": "1", "second": "2", "third": "3", "fourth": "4", "fifth": "5", "sixth": "6",
	"seventh": "7", "eighth": "8", "ninth": "9", "tenth": "10", "eleventh": "11", "twelfth": "12",
}

// nycSearchKey changes only NYC NUMBERED addresses. No fuzzy nearest lookup,
// no inferred ranges, and no cross-borough substitution. Historic long
// designation strings remain exact literal aliases, names unchanged.
func nycSearchKey(raw string) string {
	q := searchKey(raw)
	q = strings.ReplaceAll(q, ".", "")
	// Optional borough/city qualifiers can appear before or after an address.
	for _, prefix := range []string{"manhattan, ", "manhattan ", "new york, ", "new york city, ", "nyc, "} {
		if strings.HasPrefix(q, prefix) {
			q = strings.TrimSpace(strings.TrimPrefix(q, prefix))
			break
		}
	}
	for _, suffix := range []string{", manhattan, ny", ", manhattan, new york", ", manhattan, nyc", ", manhattan", " manhattan", ", new york city", ", new york, ny", ", new york", ", nyc", ", ny"} {
		if strings.HasSuffix(q, suffix) {
			q = strings.TrimSpace(strings.TrimSuffix(q, suffix))
			break
		}
	}
	words := strings.Fields(q)
	if len(words) == 0 || !nycHouse.MatchString(words[0]) {
		return searchKey(raw)
	}
	if strings.ContainsAny(q, "(),;") {
		return searchKey(raw)
	}
	for i := 1; i < len(words); i++ {
		if replacement, ok := nycStreetWords[words[i]]; ok {
			words[i] = replacement
		} else if m := nycOrdinal.FindStringSubmatch(words[i]); m != nil {
			words[i] = m[1]
		}
	}
	street := strings.Join(words[1:], " ")
	if street == "ave of the americas" {
		return words[0] + " 6 ave"
	}
	return strings.Join(words, " ")
}

// NYCNumericAddressKey for strict source matching by unified retrieval and
// free photo search. Preserve exact house suffix, no ranges/units/aliases.
func NYCNumericAddressKey(raw string) string {
	q := nycSearchKey(raw)
	words := strings.Fields(q)
	if len(words) < 2 || !nycHouse.MatchString(words[0]) || strings.ContainsAny(q, "(),;/") {
		return ""
	}
	for _, w := range words[1:] {
		if w == "unit" || w == "apt" || w == "rear" || w == "suite" {
			return ""
		}
	}
	for _, other := range []string{" brooklyn", " queens", " bronx", " staten island"} {
		if strings.HasSuffix(q, other) {
			return ""
		}
	}
	if !strings.ContainsFunc(strings.Join(words[1:], " "), unicode.IsLetter) {
		return ""
	}
	return q
}
func nycExactAddress(raw string) bool { return NYCNumericAddressKey(raw) != "" }

func metroSearchKey(city, q string) string {
	if city == NYCCityID {
		return nycSearchKey(q)
	}
	return searchKey(q)
}
