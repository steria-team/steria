package httpapi

import (
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

// Public DTOs are intentionally independent of owner response types. Adding
// a field to House, Detail, City, a trace, or UnifiedDetail does not publish it.
type publicSourceDTO struct {
	URL        string `json:"url"`
	Title      string `json:"title,omitempty"`
	SourceID   string `json:"source_id,omitempty"`
	Match      string `json:"match,omitempty"`
	License    string `json:"license,omitempty"`
	LicenseURL string `json:"license_url,omitempty"`
	Snapshot   string `json:"snapshot,omitempty"`
}
type publicFactDTO struct {
	Value      string          `json:"value"`
	Source     publicSourceDTO `json:"source"`
	CheckedAt  string          `json:"checked_at"`
	Confidence string          `json:"confidence,omitempty"`
	Verified   *bool           `json:"verified,omitempty"`
	Evidence   string          `json:"evidence,omitempty"`
	Precision  string          `json:"precision,omitempty"`
}
type publicBuildingFactDTO struct {
	Value      string          `json:"value,omitempty"`
	Confidence string          `json:"confidence"`
	Conflict   bool            `json:"conflict,omitempty"`
	CheckedAt  string          `json:"checked_at,omitempty"`
	Sources    []publicFactDTO `json:"sources,omitempty"`
}
type publicCityDTO struct {
	ID            string         `json:"id"`
	Name          string         `json:"name"`
	Lat           float64        `json:"lat"`
	Lon           float64        `json:"lon"`
	Zoom          int            `json:"zoom"`
	Bounds        citymap.Bounds `json:"bounds"`
	Footprints    bool           `json:"footprints"`
	Coverage      string         `json:"coverage,omitempty"`
	CoverageNote  string         `json:"coverage_note,omitempty"`
	Snapshot      string         `json:"snapshot,omitempty"`
	SiteCount     int            `json:"site_count,omitempty"`
	BuildingCount int            `json:"building_count,omitempty"`
}
type publicPhotoDTO struct {
	URL                       string `json:"url"`
	Page                      string `json:"page"`
	Author                    string `json:"author"`
	License                   string `json:"license"`
	LicenseURL                string `json:"license_url"`
	CaptureDate               string `json:"capture_date,omitempty"`
	CurrentAppearanceVerified *bool  `json:"current_appearance_verified,omitempty"`
}
type publicPurposeDTO struct {
	Now       string   `json:"now,omitempty"`
	Was       string   `json:"was,omitempty"`
	AI        bool     `json:"ai,omitempty"`
	Sources   []string `json:"sources,omitempty"`
	CheckedAt string   `json:"checked_at,omitempty"`
}
type publicHouseDTO struct {
	BuildingFacts                       map[string]publicBuildingFactDTO `json:"building_facts,omitempty"`
	SiteScope                           string                           `json:"site_scope,omitempty"`
	SiteInfo                            map[string]publicFactDTO         `json:"site_info,omitempty"`
	ResearchInfo                        map[string]publicFactDTO         `json:"research_info,omitempty"`
	ResearchSources                     []publicSourceDTO                `json:"research_sources,omitempty"`
	DistrictID                          string                           `json:"district_id,omitempty"`
	CityID                              string                           `json:"city_id,omitempty"`
	FeatureID                           string                           `json:"feature_id,omitempty"`
	Address                             string                           `json:"r_adress"`
	Name                                string                           `json:"r_name"`
	Architect                           *string                          `json:"r_architect"`
	Style                               *string                          `json:"r_style"`
	Years                               *string                          `json:"r_years_string"`
	Lat                                 *float64                         `json:"lat"`
	Lon                                 *float64                         `json:"lon"`
	Photo                               *publicPhotoDTO                  `json:"photo,omitempty"`
	Illustration                        string                           `json:"illustration,omitempty"`
	IllustrationBeta                    string                           `json:"illustration_beta,omitempty"`
	IllustrationApproximate             string                           `json:"illustration_approximate,omitempty"`
	IllustrationApproximateGeometryOnly bool                             `json:"illustration_approximate_geometry_only,omitempty"`
	IllustrationApproximateGeometry     string                           `json:"illustration_approximate_geometry,omitempty"`
	Purpose                             *publicPurposeDTO                `json:"purpose,omitempty"`
}
type publicDetailDTO struct {
	BuildingFacts map[string]publicBuildingFactDTO `json:"building_facts,omitempty"`
	ID            string                           `json:"id"`
	City          string                           `json:"city"`
	DistrictID    string                           `json:"district_id,omitempty"`
	Status        string                           `json:"status"`
	PhotoStatus   string                           `json:"photo_status"`
	House         *publicHouseDTO                  `json:"house,omitempty"`
	Name          string                           `json:"name,omitempty"`
	Address       string                           `json:"address,omitempty"`
	Lat           float64                          `json:"lat"`
	Lon           float64                          `json:"lon"`
	Sources       []publicSourceDTO                `json:"sources"`
	Info          map[string]publicFactDTO         `json:"info,omitempty"`
	SiteScope     string                           `json:"site_scope,omitempty"`
	SiteInfo      map[string]publicFactDTO         `json:"site_info,omitempty"`
}
type publicUnifiedDTO struct {
	City                string                           `json:"city"`
	ID                  string                           `json:"id"`
	RequestedID         string                           `json:"requested_id"`
	Accuracy            string                           `json:"accuracy"`
	Status              string                           `json:"status"`
	Reason              string                           `json:"reason"`
	SearchAvailable     bool                             `json:"search_available"`
	FreeSearchAvailable bool                             `json:"free_search_available"`
	EntryAvailable      bool                             `json:"entry_available"`
	MissingFields       []string                         `json:"missing_fields"`
	FoundFields         []string                         `json:"found_fields"`
	FilteredFields      []string                         `json:"filtered_fields"`
	BuildingFacts       map[string]publicBuildingFactDTO `json:"building_facts"`
}
type publicFeatureProperties struct {
	Name              string                   `json:"name,omitempty"`
	Address           string                   `json:"address,omitempty"`
	Source            string                   `json:"source"`
	SourceURL         string                   `json:"source_url,omitempty"`
	HasInfo           bool                     `json:"has_info"`
	HasMeaningfulInfo *bool                    `json:"has_meaningful_info,omitempty"`
	LegacyID          string                   `json:"legacy_id,omitempty"`
	DistrictID        string                   `json:"district_id,omitempty"`
	Reported          map[string]publicFactDTO `json:"reported,omitempty"`
	SiteScope         string                   `json:"site_scope,omitempty"`
	SiteReported      map[string]publicFactDTO `json:"site_reported,omitempty"`
}
type publicGeometryDTO struct {
	Type        string `json:"type"`
	Coordinates any    `json:"coordinates"`
}

func projectGeometry(g citymap.Geometry) (publicGeometryDTO, bool) {
	o := publicGeometryDTO{Type: g.Type}
	switch g.Type {
	case "Point":
		var coordinates []float64
		if json.Unmarshal(g.Coordinates, &coordinates) != nil || len(coordinates) != 2 {
			return o, false
		}
		o.Coordinates = coordinates
	case "Polygon":
		var coordinates [][][]float64
		if json.Unmarshal(g.Coordinates, &coordinates) != nil || len(coordinates) == 0 {
			return o, false
		}
		o.Coordinates = coordinates
	case "MultiPolygon":
		var coordinates [][][][]float64
		if json.Unmarshal(g.Coordinates, &coordinates) != nil || len(coordinates) == 0 {
			return o, false
		}
		o.Coordinates = coordinates
	default:
		return o, false
	}
	return o, true
}

type publicFeatureDTO struct {
	Type       string                  `json:"type"`
	ID         string                  `json:"id"`
	Geometry   publicGeometryDTO       `json:"geometry"`
	Properties publicFeatureProperties `json:"properties"`
}
type publicSiteEvidence struct {
	Scope                   string `json:"scope"`
	Relationship            string `json:"relationship"`
	Name                    string `json:"name"`
	Address                 string `json:"address,omitempty"`
	Category                string `json:"category,omitempty"`
	SourceID                string `json:"source_id,omitempty"`
	SourceURL               string `json:"source_url"`
	CatalogURL              string `json:"catalog_url,omitempty"`
	Publisher               string `json:"publisher"`
	License                 string `json:"license"`
	CheckedAt               string `json:"checked_at"`
	MappedNameStatus        string `json:"mapped_name_status,omitempty"`
	HistoricalName          string `json:"historical_name,omitempty"`
	HistoricalNameSourceURL string `json:"historical_name_source_url,omitempty"`
	AddressSourceURL        string `json:"address_source_url,omitempty"`
	LocationEvidenceURL     string `json:"location_evidence_url,omitempty"`
	LocationEvidenceKind    string `json:"location_evidence_kind,omitempty"`
	CorroboratingSourceURL  string `json:"corroborating_source_url,omitempty"`
	CorroboratingPublisher  string `json:"corroborating_publisher,omitempty"`
}
type publicOSMIdentity struct {
	Name          string              `json:"name,omitempty"`
	Aliases       []string            `json:"aliases,omitempty"`
	Address       string              `json:"address,omitempty"`
	Locality      string              `json:"locality,omitempty"`
	Scope         string              `json:"scope"`
	Decision      string              `json:"decision"`
	SourceURL     string              `json:"source_url,omitempty"`
	SourceID      string              `json:"source_id,omitempty"`
	SourceVersion int                 `json:"source_version,omitempty"`
	BuildingType  string              `json:"building_type,omitempty"`
	Purpose       string              `json:"purpose,omitempty"`
	Snapshot      string              `json:"snapshot"`
	Provenance    string              `json:"provenance"`
	Reason        string              `json:"reason"`
	SiteEvidence  *publicSiteEvidence `json:"site_evidence,omitempty"`
}
type publicOSMResult struct {
	FeatureID string            `json:"feature_id"`
	Identity  publicOSMIdentity `json:"identity"`
	Lat       float64           `json:"lat"`
	Lon       float64           `json:"lon"`
}
type publicSuggestion struct {
	Type      string `json:"type"`
	Title     string `json:"title"`
	Subtitle  string `json:"subtitle"`
	Query     string `json:"query"`
	FeatureID string `json:"feature_id,omitempty"`
	CityID    string `json:"city_id,omitempty"`
	Name      string `json:"name,omitempty"`
	Address   string `json:"address,omitempty"`
}

var publicEmail = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)
var publicPhone = regexp.MustCompile(`\+[0-9]{1,3}[0-9 ()-]{7,}[0-9]`)
var publicDNSLabel = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?$`)

func publicText(raw string, max int) string {
	v := strings.TrimSpace(raw)
	if v == "" || !utf8.ValidString(v) || utf8.RuneCountInString(v) > max ||
		strings.ContainsAny(v, "<>") || strings.Contains(v, "://") || publicEmail.MatchString(v) || publicPhone.MatchString(v) || strings.ContainsFunc(v, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) }) {
		return ""
	}
	return v
}
func publicOptional(v *string, max int) *string {
	if v != nil {
		if s := publicText(*v, max); s != "" {
			return &s
		}
	}
	return nil
}
func publicDay(raw string) string {
	if t, e := time.Parse(time.RFC3339, raw); e == nil {
		return t.UTC().Format(time.DateOnly)
	}
	if _, e := time.Parse(time.DateOnly, raw); e == nil {
		return raw
	}
	return ""
}
func publicCitationHost(raw string) bool {
	if len(raw) > 1500 || strings.ContainsAny(raw, "\r\n\t<>\" ") {
		return false
	}
	u, e := url.Parse(raw)
	if e != nil || u.Scheme != "https" || u.User != nil || u.Port() != "" || net.ParseIP(u.Hostname()) != nil {
		return false
	}
	labels := strings.Split(strings.ToLower(u.Hostname()), ".")
	if len(labels) < 2 {
		return false
	}
	switch labels[len(labels)-1] {
	case "local", "localhost", "internal", "lan", "home", "corp", "private", "intranet", "localdomain", "invalid", "test", "example", "onion":
		return false
	}
	for _, label := range labels {
		if !publicDNSLabel.MatchString(label) {
			return false
		}
	}
	return true
}
func publicCitation(raw string) string {
	if !publicCitationHost(raw) {
		return ""
	}
	u, _ := url.Parse(raw)
	if (u.RawQuery != "" || u.Fragment != "" || u.ForceQuery) && !houses.QueryPage(raw) {
		return ""
	}
	return raw
}
func projectSource(s houses.ResearchSource, canonical bool) publicSourceDTO {
	u := publicCitation(s.URL)
	// Canonical claims have already passed cleanClaim's exact approved
	// exceptions (reviewed Bangkok links and municipal page fragments).
	if canonical && publicCitationHost(s.URL) {
		u = s.URL
	}
	return publicSourceDTO{URL: u, Title: publicText(s.Title, 160), SourceID: publicText(s.SourceID, 180),
		Match: publicText(s.Match, 80), License: publicText(s.License, 80), LicenseURL: publicCitation(s.LicenseURL), Snapshot: publicText(s.Snapshot, 64)}
}

// Reuse the existing canonical claim validation and conflict rules, never
// rerun any research or alter a stored fact. Additional public protection
// removes private-looking hostnames and exact activity timestamps.
func projectFact(s houses.ResearchFact) publicFactDTO {
	return publicFactDTO{Value: s.Value, Source: projectSource(s.Source, true),
		CheckedAt: publicDay(s.CheckedAt), Confidence: s.Confidence, Verified: s.Verified,
		Evidence: publicText(s.Evidence, 80), Precision: publicText(s.Precision, 80)}
}
func publicFacts(in map[string]houses.BuildingFact) map[string]publicBuildingFactDTO {
	if in == nil {
		return nil
	}
	claims := map[string][]houses.ResearchFact{}
	for field, f := range in {
		for _, s := range f.Sources {
			// Old SPB AI purpose duplicated the entire composite as one
			// claim per source. Its original source list can already be
			// incomplete by this layer. Only independent canonical claims,
			// not legacy shared citations, may enter public building facts.
			if s.Evidence != "legacy_ai_citations_shared" && publicCitationHost(s.Source.URL) && publicText(s.Value, 300) != "" {
				claims[field] = append(claims[field], s)
			}
		}
	}
	out := map[string]publicBuildingFactDTO{}
	for field, f := range houses.BuildBuildingFacts(claims) {
		p := publicBuildingFactDTO{Value: f.Value, Confidence: f.Confidence, Conflict: f.Conflict, CheckedAt: publicDay(f.CheckedAt)}
		for _, s := range f.Sources {
			p.Sources = append(p.Sources, projectFact(s))
		}
		out[field] = p
	}
	return out
}
func publicInfo(in map[string]houses.ResearchFact) map[string]publicFactDTO {
	out := map[string]publicFactDTO{}
	for field, f := range in {
		if f.Evidence == "legacy_ai_citations_shared" || !publicCitationHost(f.Source.URL) || publicText(f.Value, 300) == "" {
			continue
		}
		claims := houses.MergeBuildingClaims(nil, map[string]houses.ResearchFact{field: f})
		if found := claims[field]; len(found) > 0 {
			out[field] = projectFact(found[0])
		} else if (field == "historical_address" && f.Precision == "designation_address" ||
			field == "historical_secondary_use" && f.Precision == "secondary_use_at_designation") &&
			f.Source.URL == "https://data.cityofnewyork.us/d/gpmc-yuvp" && f.Confidence == "source_reported" &&
			f.Verified != nil && !*f.Verified && f.Evidence == "source_dataset" && f.Source.Match == "bin_bbl_geometry" &&
			publicText(f.Value, 300) != "" {
			// These two public LPC dataset fields are display-only and
			// not canonical building claims or general new field names.
			out[field] = publicFactDTO{Value: publicText(f.Value, 300), Source: projectSource(f.Source, false),
				CheckedAt: publicDay(f.CheckedAt), Confidence: "source_reported", Verified: f.Verified,
				Evidence: "source_dataset", Precision: f.Precision}
		} else if (field == "imported_name" || field == "imported_address") &&
			f.Source.URL == "https://kontikimaps.ru/how-old/cities250/datasets/" &&
			f.Source.License == "ODbL-1.0" && f.Confidence == "source_reported" &&
			f.Verified != nil && !*f.Verified && f.Evidence == "source_dataset" &&
			(f.Source.Match == "exact_address_geometry" || f.Source.Match == "exact_name_geometry") {
			// Preserve historical labels explicitly marked as imported alternatives,
			// never promote them to the canonical current address or name.
			out[field] = publicFactDTO{Value: publicText(f.Value, 300), Source: projectSource(f.Source, false),
				CheckedAt: publicDay(f.CheckedAt), Confidence: "source_reported", Verified: f.Verified,
				Evidence: "source_dataset"}
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}
func publicSources(facts map[string]publicBuildingFactDTO, infos ...map[string]publicFactDTO) []publicSourceDTO {
	out := []publicSourceDTO{}
	seen := map[string]bool{}
	add := func(s publicSourceDTO) {
		if s.URL != "" && !seen[s.URL] {
			seen[s.URL] = true
			out = append(out, s)
		}
	}
	for _, field := range append(append(append([]string{}, houses.BuildingFieldNames...), houses.RegisterFieldNames...), "historical_address", "historical_secondary_use", "imported_name", "imported_address") {
		for _, f := range facts[field].Sources {
			add(f.Source)
		}
		for _, info := range infos {
			if f, ok := info[field]; ok {
				add(f.Source)
			}
		}
	}
	return out
}
func publicPurposeOf(p *houses.Purpose) *publicPurposeDTO {
	if p == nil {
		return nil
	}
	o := &publicPurposeDTO{Now: publicText(p.Now, 300), Was: publicText(p.Was, 300), AI: p.AI, CheckedAt: publicDay(p.CheckedAt)}
	for _, s := range p.Sources {
		u := publicCitation(s)
		// Legacy cached purpose text has no per-source attribution. If any
		// source is excluded, the entire composite cannot be safely divided.
		if u == "" {
			return nil
		}
		o.Sources = append(o.Sources, u)
	}
	if o.Now == "" && o.Was == "" || o.AI && len(o.Sources) == 0 {
		return nil
	}
	return o
}
func publicSiteScope(s string) string {
	if s == "site" || s == "building" || s == "organization" {
		return s
	}
	return ""
}

func publicMediaLink(raw, variant string, h houses.House, m *publicMedia) string {
	if raw == "" || m == nil {
		return ""
	}
	u, e := url.Parse(raw)
	if e != nil || u.IsAbs() || u.Host != "" || u.Fragment != "" {
		return ""
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil {
		return ""
	}
	p := illustrationPath + h.ID()
	if variant != "classic" {
		p += "/" + variant
	}
	if u.Path != p || u.EscapedPath() != u.Path {
		return ""
	}
	rec, ok := m.matchHouse(variant, h.ID(), h)
	if !ok {
		return ""
	}
	for k, v := range q {
		if len(v) != 1 || !containsPublicKey([]string{"city", "feature_id", "v"}, k) ||
			k == "city" && v[0] != rec.City || k == "feature_id" && v[0] != rec.FeatureID || k == "v" && !publicID.MatchString(v[0]) {
			return ""
		}
	}
	return raw
}
func publicPhotoOf(h houses.House, m *publicMedia) *publicPhotoDTO {
	if h.Photo == nil || m == nil {
		return nil
	}
	p := h.Photo
	id, ok := strings.CutPrefix(p.URL, houses.PhotoPath)
	if !ok || !publicMediaID.MatchString(id) {
		return nil
	}
	rec, ok := m.matchHouse("photo", id, h)
	if !ok || rec.SourcePage != p.Page || rec.Author != p.Author || rec.License != p.License ||
		p.LicenseURL != "" && rec.LicenseURL != p.LicenseURL {
		return nil
	}
	return &publicPhotoDTO{URL: p.URL, Page: rec.SourcePage, Author: rec.Author, License: rec.License,
		LicenseURL: rec.LicenseURL, CaptureDate: publicText(p.CaptureDate, 100), CurrentAppearanceVerified: p.CurrentAppearanceVerified}
}

// Legacy scalar fields may contain baseline display values as well as
// canonical researched values. A raw value identical to a rejected private
// claim must not survive through the compatibility scalar. Independent
// immutable map/catalog baseline fields are retained.
func publicRawFact(raw, field string, old map[string]houses.BuildingFact, visible map[string]publicBuildingFactDTO) string {
	found := false
	for _, claim := range old[field].Sources {
		if strings.TrimSpace(claim.Value) == strings.TrimSpace(raw) {
			found = true
		}
	}
	if found {
		for _, claim := range visible[field].Sources {
			if strings.TrimSpace(claim.Value) == strings.TrimSpace(raw) {
				return raw
			}
		}
		return ""
	}
	return raw
}
func publicRawOptional(raw *string, field string, old map[string]houses.BuildingFact, visible map[string]publicBuildingFactDTO, max int) *string {
	if raw == nil {
		return nil
	}
	value := publicRawFact(*raw, field, old, visible)
	return publicOptional(&value, max)
}
func publicHouseOf(h houses.House, m *publicMedia) publicHouseDTO {
	facts := publicFacts(h.BuildingFacts)
	info := publicInfo(h.ResearchInfo)
	site := publicInfo(h.SiteInfo)
	o := publicHouseDTO{BuildingFacts: facts, ResearchInfo: info, SiteInfo: site, SiteScope: publicSiteScope(h.SiteScope),
		ResearchSources: publicSources(facts, info, site), DistrictID: publicText(h.DistrictID, 80), CityID: publicText(h.CityID, 16), FeatureID: publicText(h.FeatureID, 120),
		Name: publicText(publicRawFact(h.Name, "name", h.BuildingFacts, facts), 600), Address: publicText(publicRawFact(h.Address, "address", h.BuildingFacts, facts), 600), Architect: publicRawOptional(h.Architect, "architect", h.BuildingFacts, facts, 600), Style: publicRawOptional(h.Style, "style", h.BuildingFacts, facts, 300), Years: publicRawOptional(h.Years, "years", h.BuildingFacts, facts, 300),
		Lat: h.Lat, Lon: h.Lon, Purpose: publicPurposeOf(h.Purpose), Photo: publicPhotoOf(h, m)}
	o.Illustration = publicMediaLink(h.Illustration, "classic", h, m)
	o.IllustrationBeta = publicMediaLink(h.IllustrationBeta, "beta", h, m)
	o.IllustrationApproximate = publicMediaLink(h.IllustrationApproximate, "approximate", h, m)
	if o.IllustrationApproximate != "" {
		o.IllustrationApproximateGeometryOnly = h.IllustrationApproximateGeometryOnly
		o.IllustrationApproximateGeometry = publicText(h.IllustrationApproximateGeometry, 300)
	}
	return o
}
func publicHouses(in []houses.House, m *publicMedia) []publicHouseDTO {
	out := make([]publicHouseDTO, 0, len(in))
	for _, h := range in {
		out = append(out, publicHouseOf(h, m))
	}
	return out
}
func publicUseful(facts map[string]publicBuildingFactDTO) int {
	n := 0
	for _, field := range []string{"years", "style", "purpose", "original_purpose", "architect"} {
		f := facts[field]
		if f.Value != "" || f.Conflict {
			n++
		}
	}
	return n
}
func publicDetailOf(d citymap.Detail, rawHouse json.RawMessage, m *publicMedia) (publicDetailDTO, bool) {
	facts := publicFacts(d.BuildingFacts)
	info, site := publicInfo(d.Info), publicInfo(d.SiteInfo)
	o := publicDetailDTO{BuildingFacts: facts, ID: d.ID, City: d.City, DistrictID: publicText(d.DistrictID, 80),
		Name: publicText(publicRawFact(d.Name, "name", d.BuildingFacts, facts), 600), Address: publicText(publicRawFact(d.Address, "address", d.BuildingFacts, facts), 600), Lat: d.Lat, Lon: d.Lon, Info: info, SiteInfo: site, SiteScope: publicSiteScope(d.SiteScope), PhotoStatus: "not_published"}
	if len(rawHouse) > 0 && string(rawHouse) != "null" {
		var h houses.House
		if json.Unmarshal(rawHouse, &h) != nil {
			return o, false
		}
		pub := publicHouseOf(h, m)
		o.House = &pub
		if len(facts) == 0 {
			facts = pub.BuildingFacts
			o.BuildingFacts = facts
		}
		if pub.Photo != nil {
			o.PhotoStatus = "ready"
		}
	}
	o.Status = "metadata_only"
	if n := publicUseful(facts); n > 0 {
		if n == 5 {
			o.Status = "known"
		} else {
			o.Status = "partial"
		}
	}
	o.Sources = publicSources(facts, info, site)
	// Keep only locally imported map/source attribution, not unaccepted
	// candidate photo URLs or owner/research metadata.
	if len(d.Sources) > 0 {
		s := projectSource(d.Sources[0], false)
		if strings.HasPrefix(s.URL, "https://www.openstreetmap.org/") || strings.HasPrefix(s.URL, "https://kontikimaps.ru/") || strings.HasPrefix(s.URL, "https://data.cityofnewyork.us/") {
			found := false
			for _, old := range o.Sources {
				if old.URL == s.URL {
					found = true
				}
			}
			if !found {
				o.Sources = append(o.Sources, s)
			}
		}
	}
	return o, true
}
func publicUnifiedOf(d citymap.UnifiedDetail) publicUnifiedDTO {
	facts := publicFacts(d.BuildingFacts)
	o := publicUnifiedDTO{City: d.City, ID: d.ID, RequestedID: d.RequestedID, Accuracy: d.Accuracy,
		Status: "not_tried", Reason: "public_read_only", BuildingFacts: facts, MissingFields: []string{}, FoundFields: []string{}, FilteredFields: []string{}}
	for _, field := range []string{"years", "style", "purpose", "original_purpose", "architect"} {
		f := facts[field]
		if f.Value == "" && !f.Conflict {
			o.MissingFields = append(o.MissingFields, field)
		}
	}
	// The exact same mode-hidden keys must reach guests, including registry
	// fields that are never search targets. An explicit unknown value blocks
	// a client from accidentally reinstating the unfiltered base card.
	for _, field := range append([]string{"years", "style", "purpose", "original_purpose", "architect"}, houses.RegisterFieldNames...) {
		if !containsPublicKey(d.FilteredFields, field) {
			continue
		}
		o.FilteredFields = append(o.FilteredFields, field)
		if _, ok := facts[field]; !ok {
			if facts == nil {
				facts = map[string]publicBuildingFactDTO{}
				o.BuildingFacts = facts
			}
			facts[field] = publicBuildingFactDTO{Confidence: "unknown"}
		}
	}
	if len(o.MissingFields) == 0 {
		o.Status = "known"
	} else if publicUseful(facts) > 0 {
		o.Status = "partial"
	}
	return o
}
func publicOSMOf(in citymap.OSMIdentity) publicOSMIdentity {
	o := publicOSMIdentity{Name: publicText(in.Name, 600), Address: publicText(in.Address, 600), Locality: publicText(in.Locality, 120),
		Scope: publicSiteScope(in.Scope), Decision: publicText(in.Decision, 80), SourceURL: publicCitation(in.SourceURL), SourceID: publicText(in.SourceID, 180),
		SourceVersion: in.SourceVersion, BuildingType: publicText(in.BuildingType, 80), Purpose: publicText(in.Purpose, 300), Snapshot: publicText(in.Snapshot, 64),
		Provenance: publicText(in.Provenance, 80), Reason: publicText(in.Reason, 100)}
	for _, a := range in.Aliases {
		if v := publicText(a, 600); v != "" {
			o.Aliases = append(o.Aliases, v)
		}
	}
	if s := in.SiteEvidence; s != nil && s.Scope == "site" && publicCitation(s.SourceURL) != "" {
		o.SiteEvidence = &publicSiteEvidence{Scope: "site", Relationship: publicText(s.Relationship, 120), Name: publicText(s.Name, 600), Address: publicText(s.Address, 600),
			Category: publicText(s.Category, 100), SourceID: publicText(s.SourceID, 180), SourceURL: publicCitation(s.SourceURL), CatalogURL: publicCitation(s.CatalogURL),
			Publisher: publicText(s.Publisher, 200), License: publicText(s.License, 200), CheckedAt: publicDay(s.CheckedAt), MappedNameStatus: publicText(s.MappedNameStatus, 100),
			HistoricalName: publicText(s.HistoricalName, 600), HistoricalNameSourceURL: publicCitation(s.HistoricalNameSourceURL), AddressSourceURL: publicCitation(s.AddressSourceURL),
			LocationEvidenceURL: publicCitation(s.LocationEvidenceURL), LocationEvidenceKind: publicText(s.LocationEvidenceKind, 120), CorroboratingSourceURL: publicCitation(s.CorroboratingSourceURL),
			CorroboratingPublisher: publicText(s.CorroboratingPublisher, 200)}
	}
	return o
}

// projectPublicFeed and projectPublicMap are used by the old captured JSON
// compatibility path and the typed local guest path. Keep one sanitization
// implementation for every mode.
func projectPublicFeed(in cityFeedResult, m *publicMedia) (any, bool) {
	if in.Houses == nil {
		return nil, false
	}
	var featured *[]publicHouseDTO
	if in.FeaturedHouses != nil && *in.FeaturedHouses != nil {
		// A featured photo unavailable for guests is not a photo-bearing
		// featured card. Ordinary catalog rows are never removed.
		visible := []publicHouseDTO{}
		for _, h := range publicFeedHouses(*in.FeaturedHouses, m) {
			if h.Photo != nil {
				visible = append(visible, h)
			}
		}
		featured = &visible
	}
	return struct {
		FeaturedHouses *[]publicHouseDTO `json:"featured_houses,omitempty"`
		Houses         []publicHouseDTO  `json:"houses"`
		Total          int               `json:"total"`
		NextOffset     *int              `json:"next_offset,omitempty"`
	}{featured, publicFeedHouses(in.Houses, m), in.Total, in.NextOffset}, true
}

func publicFeedHouses(in []houses.House, m *publicMedia) []publicHouseDTO {
	// The owner wire shape omits empty building_facts maps. The typed path
	// must retain the same nil/empty semantics without a JSON round trip.
	out := make([]publicHouseDTO, 0, len(in))
	for _, h := range in {
		if len(h.BuildingFacts) == 0 {
			h.BuildingFacts = nil
		}
		out = append(out, publicHouseOf(h, m))
	}
	return out
}

func projectPublicMap(in citymap.FeatureCollection) (any, bool) {
	if in.Features == nil {
		return nil, false
	}
	out := make([]publicFeatureDTO, 0, len(in.Features))
	for _, f := range in.Features {
		p := f.Properties
		geometry, ok := projectGeometry(f.Geometry)
		if !ok {
			return nil, false
		}
		reported, site := publicInfo(p.Reported), publicInfo(p.SiteReported)
		name, address := p.Name, p.Address
		if f, ok := p.Reported["name"]; ok && strings.TrimSpace(f.Value) == strings.TrimSpace(name) && reported["name"].Value == "" {
			name = ""
		}
		if f, ok := p.Reported["address"]; ok && strings.TrimSpace(f.Value) == strings.TrimSpace(address) && reported["address"].Value == "" {
			address = ""
		}
		hasInfo, meaningful := p.HasInfo, p.HasMeaningfulInfo
		// If the pack reports evidence but none survives the public
		// projection, do not advertise that hidden evidence on the map.
		if len(p.Reported)+len(p.SiteReported) > 0 && len(reported)+len(site) == 0 {
			hasInfo = false
			no := false
			meaningful = &no
		}
		out = append(out, publicFeatureDTO{f.Type, f.ID, geometry, publicFeatureProperties{publicText(name, 600), publicText(address, 600), publicText(p.Source, 100),
			publicCitation(p.SourceURL), hasInfo, meaningful, publicText(p.LegacyID, 80), publicText(p.DistrictID, 80), reported, publicSiteScope(p.SiteScope), site}})
	}
	return struct {
		Type      string             `json:"type"`
		Features  []publicFeatureDTO `json:"features"`
		Truncated bool               `json:"truncated"`
	}{in.Type, out, in.Truncated}, true
}

func projectPublicRead(route publicReadRoute, raw []byte, m *publicMedia) (any, bool) {
	switch route.kind {
	case publicCities:
		var in struct {
			Cities []citymap.City `json:"cities"`
		}
		if json.Unmarshal(raw, &in) != nil || in.Cities == nil {
			return nil, false
		}
		out := make([]publicCityDTO, 0, len(in.Cities))
		for _, c := range in.Cities {
			out = append(out, publicCityDTO{c.ID, publicText(c.Name, 100), c.Lat, c.Lon, c.Zoom, c.Bounds, c.Footprints,
				publicText(c.Coverage, 600), publicText(c.CoverageNote, 600), publicText(c.Snapshot, 64), c.SiteCount, c.BuildingCount})
		}
		return struct {
			Cities []publicCityDTO `json:"cities"`
		}{out}, true
	case publicFeed:
		var in cityFeedResult
		if json.Unmarshal(raw, &in) != nil {
			return nil, false
		}
		return projectPublicFeed(in, m)
	case publicMap:
		var in citymap.FeatureCollection
		if json.Unmarshal(raw, &in) != nil {
			return nil, false
		}
		return projectPublicMap(in)
	case publicOSMSearch:
		var in struct {
			Enabled bool                      `json:"enabled"`
			Results []citymap.OSMSearchResult `json:"results"`
		}
		if json.Unmarshal(raw, &in) != nil || in.Results == nil {
			return nil, false
		}
		out := make([]publicOSMResult, 0, len(in.Results))
		for _, x := range in.Results {
			out = append(out, publicOSMResult{x.FeatureID, publicOSMOf(x.Identity), x.Lat, x.Lon})
		}
		return struct {
			Enabled bool              `json:"enabled"`
			Results []publicOSMResult `json:"results"`
		}{in.Enabled, out}, true
	case publicOSMDetail:
		var in citymap.OSMIdentity
		if json.Unmarshal(raw, &in) != nil || in.Scope == "" {
			return nil, false
		}
		return publicOSMOf(in), true
	case publicCard:
		var in struct {
			citymap.Detail
			House json.RawMessage `json:"house"`
		}
		if json.Unmarshal(raw, &in) != nil || in.ID == "" || in.ID != route.id || in.City == "" {
			return nil, false
		}
		return publicDetailOf(in.Detail, in.House, m)
	case publicHouseRead, publicLegacyID:
		var in struct {
			houses.House
			LegacyID string `json:"legacy_id"`
		}
		if json.Unmarshal(raw, &in) != nil || in.Address == "" && in.Name == "" {
			return nil, false
		}
		o := publicHouseOf(in.House, m)
		if route.kind == publicLegacyID {
			if in.LegacyID != route.id || in.House.ID() != route.id {
				return nil, false
			}
			return struct {
				publicHouseDTO
				LegacyID string `json:"legacy_id"`
			}{o, in.LegacyID}, true
		}
		return o, true
	case publicNearby:
		var in citymap.NearbyResult
		if json.Unmarshal(raw, &in) != nil || in.Nearby == nil {
			return nil, false
		}
		type neighbor struct {
			publicHouseDTO
			Distance int `json:"distance_m"`
		}
		out := make([]neighbor, 0, len(in.Nearby))
		for _, n := range in.Nearby {
			out = append(out, neighbor{publicHouseOf(n.House, m), n.Distance})
		}
		return struct {
			House     publicHouseDTO `json:"house"`
			Nearby    []neighbor     `json:"nearby"`
			Truncated bool           `json:"truncated,omitempty"`
		}{publicHouseOf(in.House, m), out, in.Truncated}, true
	case publicArchitect:
		var in citymap.ArchitectWorks
		if json.Unmarshal(raw, &in) != nil || in.Works == nil {
			return nil, false
		}
		return struct {
			Works           []publicHouseDTO `json:"works"`
			IdentityStatus  string           `json:"identity_status,omitempty"`
			BiographyStatus string           `json:"biography_status,omitempty"`
			Attribution     string           `json:"attribution,omitempty"`
			Truncated       bool             `json:"truncated,omitempty"`
		}{publicHouses(in.Works, m),
			publicText(in.IdentityStatus, 80), publicText(in.BiographyStatus, 80), publicText(in.Attribution, 600), in.Truncated}, true
	case publicSuggest:
		var in struct {
			Suggestions []citymap.SearchSuggestion `json:"suggestions"`
		}
		if json.Unmarshal(raw, &in) != nil || in.Suggestions == nil {
			return nil, false
		}
		out := make([]publicSuggestion, 0, len(in.Suggestions))
		for _, x := range in.Suggestions {
			out = append(out, publicSuggestion{publicText(x.Type, 80), publicText(x.Title, 600), publicText(x.Subtitle, 600), publicText(x.Query, 600),
				publicText(x.FeatureID, 120), publicText(x.CityID, 16), publicText(x.Name, 600), publicText(x.Address, 600)})
		}
		return struct {
			Suggestions []publicSuggestion `json:"suggestions"`
		}{out}, true
	case publicUnified:
		var in citymap.UnifiedDetail
		if json.Unmarshal(raw, &in) != nil || in.City == "" || in.ID == "" || in.RequestedID != route.id {
			return nil, false
		}
		return publicUnifiedOf(in), true
	case publicPurpose:
		var in struct {
			houses.Purpose
			BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
		}
		if json.Unmarshal(raw, &in) != nil {
			return nil, false
		}
		p := publicPurposeOf(&in.Purpose)
		if p == nil {
			return nil, false
		}
		return struct {
			*publicPurposeDTO
			BuildingFacts map[string]publicBuildingFactDTO `json:"building_facts,omitempty"`
		}{p, publicFacts(in.BuildingFacts)}, true
	case publicBiography:
		var in pictures.Biography
		if json.Unmarshal(raw, &in) != nil {
			return nil, false
		}
		// Existing cached biography is a public architectural profile, not
		// a raw model reply. Keep only bounded text and safe citations.
		name := publicText(in.FullName, 300)
		body := publicText(strings.ReplaceAll(strings.ReplaceAll(in.Text, "\r", " "), "\n", " "), 6000)
		sources := []string{}
		for _, s := range in.Sources {
			u := publicCitation(s)
			// The biography is one cached text without per-claim provenance.
			// Never retain text supported in part by a rejected source.
			if u == "" {
				return nil, false
			}
			sources = append(sources, u)
		}
		if name == "" || body == "" || len(sources) == 0 {
			return nil, false
		}
		return struct {
			FullName string   `json:"full_name"`
			Years    string   `json:"years,omitempty"`
			Text     string   `json:"text"`
			Sources  []string `json:"sources"`
		}{name, publicText(in.Years, 80), body, sources}, true
	}
	return nil, false
}
