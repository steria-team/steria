package citymap

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// OSMIdentity describes a public source entity located in one footprint.
// Scope site never asserts that the whole building shares the POI's name,
// purpose, architect or construction date. No model or external API is used.
type OSMIdentity struct {
	Name          string               `json:"name,omitempty"`
	Aliases       []string             `json:"aliases,omitempty"`
	Address       string               `json:"address,omitempty"`
	Locality      string               `json:"locality,omitempty"`
	Scope         string               `json:"scope"`
	Decision      string               `json:"decision"`
	SourceURL     string               `json:"source_url,omitempty"`
	SourceID      string               `json:"source_id,omitempty"`
	SourceVersion int                  `json:"source_version,omitempty"`
	BuildingType  string               `json:"building_type,omitempty"`
	Purpose       string               `json:"purpose,omitempty"`
	Snapshot      string               `json:"snapshot"`
	Provenance    string               `json:"provenance"`
	Reason        string               `json:"reason"`
	SiteEvidence  *CuratedSiteEvidence `json:"site_evidence,omitempty"`
}

type osmPOI struct {
	SourceID                string `json:"source_id"`
	SourceVersion           int    `json:"source_version"`
	Lat, Lon                float64
	Name                    string
	Aliases                 []string
	Address, Locality, Kind string
}

type osmBuildingMeta struct {
	Name              string
	SourceID          string `json:"source_id"`
	SourceVersion     int    `json:"source_version"`
	Aliases           []string
	Address, Locality string
}
type osmSidecar struct {
	Version           int                        `json:"version"`
	City              string                     `json:"city"`
	MaskID            string                     `json:"mask_id"`
	Snapshot          string                     `json:"snapshot"`
	BuildingsSHA256   string                     `json:"buildings_sha256"`
	BuildingCount     int                        `json:"building_count"`
	License           string                     `json:"license"`
	BuildingTypes     map[string]string          `json:"building_types"`
	BuildingMetadata  map[string]osmBuildingMeta `json:"building_metadata"`
	BlockedFootprints []string                   `json:"blocked_footprints"`
	POIs              []osmPOI                   `json:"pois"`
}

type osmEnrichment struct {
	snapshot         string
	footprintsSHA256 string // validated uncompressed frozen source digest
	results          map[string]OSMIdentity
}

var osmNodeID = regexp.MustCompile(`^node/[1-9][0-9]{0,18}$`)
var osmBuildingType = regexp.MustCompile(`^[a-z][a-z0-9_:;-]{0,60}$`)

// EnableOSMEnrichment must run at startup, before serving requests. The
// sidecar is tied to the exact immutable uncompressed map snapshot. Missing
// or invalid data disables only this opt-in feature, never the old catalog.
func (m *Map) EnableOSMEnrichment(dir string) error {
	m.osm = nil
	if dir == "" {
		return errors.New("OSM enrichment requires map data directory")
	}
	file, err := os.Open(filepath.Join(dir, "samui-osm-enrichment.json"))
	if err != nil {
		return err
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, (4<<20)+1))
	if err != nil || len(data) > 4<<20 {
		return errors.New("invalid OSM enrichment size")
	}
	var sidecar osmSidecar
	if json.Unmarshal(data, &sidecar) != nil {
		return errors.New("invalid OSM enrichment JSON")
	}
	hash, err := samuiSnapshotHash(dir)
	if err != nil || hash != sidecar.BuildingsSHA256 {
		return errors.New("OSM enrichment does not match the map snapshot")
	}
	idx := m.indexes["samui"]
	if idx == nil || sidecar.Version != 1 || sidecar.City != "samui" || sidecar.MaskID != "osm:relation:16507025" || sidecar.License != "ODbL-1.0" || len(sidecar.POIs) > 10000 || sidecar.BuildingCount != len(idx.features) || len(sidecar.BuildingTypes) > len(idx.features) {
		return errors.New("invalid OSM enrichment metadata")
	}
	if _, err := time.Parse(time.RFC3339, sidecar.Snapshot); err != nil {
		return errors.New("invalid OSM enrichment date")
	}
	for id, typ := range sidecar.BuildingTypes {
		if idx.features[id] == nil || !osmBuildingType.MatchString(typ) {
			return errors.New("invalid OSM building type")
		}
	}
	results := &osmEnrichment{snapshot: sidecar.Snapshot, footprintsSHA256: hash, results: map[string]OSMIdentity{}}
	seen := map[string]bool{}
	matches := map[string][]osmPOI{}
	ambiguous := map[string]bool{}
	blocked := map[string]bool{}
	for _, id := range sidecar.BlockedFootprints {
		if idx.features[id] == nil {
			return errors.New("invalid OSM ambiguity footprint")
		}
		ambiguous[id] = true
		blocked[id] = true
	}
	for _, poi := range sidecar.POIs {
		if seen[poi.SourceID] || !validOSMPOI(poi) {
			return errors.New("invalid OSM enrichment POI")
		}
		seen[poi.SourceID] = true
		hits, err := osmFootprints(idx, poi.Lon, poi.Lat)
		if err != nil {
			return err
		}
		if len(hits) != 1 {
			for _, f := range hits {
				ambiguous[f.ID] = true
			}
			continue
		}
		matches[hits[0].ID] = append(matches[hits[0].ID], poi)
	}
	for id, pois := range matches {
		typ := sidecar.BuildingTypes[id]
		if typ == "" {
			typ = "yes"
		}
		f := idx.features[id]
		identity := OSMIdentity{Snapshot: sidecar.Snapshot, Provenance: "osm", BuildingType: typ, Decision: "rejected", Scope: "site"}
		switch {
		case privateOSMBuilding(typ):
			identity.Reason = "private_or_residential"
		case ambiguous[id] || len(pois) != 1:
			identity.Reason = "ambiguous_poi"
		case !publicOSMName(pois[0].Name):
			identity.Reason = "anonymous_building_label"
		case !compatibleOSMBuilding(typ, pois[0].Kind):
			identity.Reason = "incompatible_building_type"
		default:
			poi := pois[0]
			if publicOSMName(f.Properties.Name) && !osmNameMatches(f.Properties.Name, poi) {
				identity.Reason = "name_conflict"
			} else if osmAddressConflict(f.Properties.Address, poi.Address) {
				identity.Reason = "address_conflict"
			} else {
				identity.Name, identity.Address, identity.Locality = poi.Name, poi.Address, poi.Locality
				identity.Aliases = publicOSMAliases(poi.Aliases)
				identity.SourceID, identity.SourceURL, identity.SourceVersion = poi.SourceID, "https://www.openstreetmap.org/"+poi.SourceID, poi.SourceVersion
				identity.Purpose = poi.Kind
				identity.Decision = "accepted"
				identity.Reason = "unique_public_poi_inside"
				// The explicit source footprint name is evidence about the
				// building itself, but an attached POI is not. Keep scope site
				// even if names agree: units, campuses and resort buildings
				// may share a name. Future explicit building-ID facts can
				// create a separate building-scoped identity.
			}
		}
		results.results[id] = identity
	}
	for id := range ambiguous {
		if _, ok := results.results[id]; !ok {
			reason := "ambiguous_footprint"
			if blocked[id] {
				reason = "ambiguous_poi"
			}
			results.results[id] = OSMIdentity{Snapshot: sidecar.Snapshot, Provenance: "osm", Decision: "rejected", Scope: "site", Reason: reason}
		}
	}
	// Direct explicit public footprint metadata is a separate, stronger source.
	// Preserve any rejection caused by ambiguous/conflicting interior POIs.
	for id, meta := range sidecar.BuildingMetadata {
		f := idx.features[id]
		typ := sidecar.BuildingTypes[id]
		if f == nil || !publicOSMBuilding(typ) || !validOSMBuildingMeta(f, meta) {
			return errors.New("invalid explicit OSM building metadata")
		}
		if !publicOSMName(meta.Name) {
			// Keep any independently named public POI as a site, but never
			// turn the building's anonymous label into a public identity.
			if _, ok := results.results[id]; !ok {
				results.results[id] = OSMIdentity{Snapshot: sidecar.Snapshot, Provenance: "osm", BuildingType: typ, Purpose: "building:" + typ, Decision: "rejected", Scope: "site", Reason: "anonymous_building_label"}
			}
			continue
		}
		if !m.uniqueFeature(f) {
			continue
		}
		if prior, ok := results.results[id]; ok && prior.Decision != "accepted" {
			continue
		}
		scope := "building"
		// Complex-type names are usually the public institution/site, not a
		// claim that individual structures share its architectural history.
		if slices.Contains([]string{"hotel", "temple", "school", "public", "sports_centre"}, typ) {
			scope = "site"
		}
		results.results[id] = OSMIdentity{Name: meta.Name, Aliases: publicOSMAliases(meta.Aliases), Address: meta.Address, Locality: meta.Locality,
			Scope: scope, Decision: "accepted", SourceID: meta.SourceID, SourceURL: f.Properties.SourceURL, SourceVersion: meta.SourceVersion, BuildingType: typ, Purpose: "building:" + typ,
			Snapshot: sidecar.Snapshot, Provenance: "osm", Reason: "explicit_named_public_footprint"}
	}
	m.osm = results
	return nil
}

func samuiSnapshotHash(dir string) (string, error) {
	file, err := os.Open(filepath.Join(dir, "samui.geojson"))
	compressed := false
	if os.IsNotExist(err) {
		file, err = os.Open(filepath.Join(dir, "samui.geojson.gz"))
		compressed = true
	}
	if err != nil {
		return "", err
	}
	defer file.Close()
	var reader io.Reader = file
	if compressed {
		stream, err := gzip.NewReader(file)
		if err != nil {
			return "", err
		}
		defer stream.Close()
		reader = stream
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(reader, (32<<20)+1))
	if err != nil || n > 32<<20 {
		return "", errors.New("invalid Samui snapshot size")
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func safeOSMText(s string, n int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= n &&
		!strings.ContainsAny(s, "@<>") && !strings.Contains(s, "://") &&
		!strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}

func validOSMPOI(p osmPOI) bool {
	if !osmNodeID.MatchString(p.SourceID) || p.SourceVersion < 1 ||
		!cityList[1].Bounds.contains(p.Lon, p.Lat) || math.IsNaN(p.Lon) || math.IsNaN(p.Lat) ||
		!safeOSMText(p.Name, 160) || strings.TrimSpace(p.Name) == "" ||
		!safeOSMText(p.Address, 400) || !safeOSMText(p.Locality, 400) ||
		len(p.Aliases) > 2 || !publicOSMKinds[p.Kind] {
		return false
	}
	for _, s := range p.Aliases {
		if !safeOSMText(s, 160) || strings.TrimSpace(s) == "" {
			return false
		}
	}
	return true
}

var publicOSMKinds = func() map[string]bool {
	out := map[string]bool{}
	for key, vals := range map[string][]string{
		"amenity":  {"restaurant", "cafe", "bar", "fast_food", "pub", "place_of_worship", "school", "library", "hospital", "clinic", "pharmacy", "bank", "marketplace", "post_office", "community_centre", "fuel"},
		"tourism":  {"hotel", "guest_house", "hostel", "museum", "attraction", "gallery", "information"},
		"shop":     {"convenience", "supermarket", "bakery", "clothes", "books", "mall", "department_store", "gift", "coffee", "florist", "chemist", "beauty", "hairdresser", "sports", "bicycle"},
		"historic": {"monument", "memorial", "castle", "ruins"},
	} {
		for _, val := range vals {
			out[key+":"+val] = true
		}
	}
	return out
}()

func publicOSMBuilding(typ string) bool {
	return slices.Contains([]string{"hotel", "retail", "commercial", "supermarket", "temple", "shrine", "school", "public", "civic", "sports_centre"}, typ)
}
func validOSMBuildingMeta(f *Feature, meta osmBuildingMeta) bool {
	if f.Properties.SourceURL != "https://www.openstreetmap.org/"+meta.SourceID ||
		!strings.HasPrefix(meta.SourceID, "way/") && !strings.HasPrefix(meta.SourceID, "relation/") ||
		!sameText(f.Properties.Name, meta.Name) || meta.SourceVersion < 1 ||
		!safeOSMText(meta.Name, 160) || !safeOSMText(meta.Address, 400) || !safeOSMText(meta.Locality, 400) || len(meta.Aliases) > 2 {
		return false
	}
	for _, alias := range meta.Aliases {
		if !safeOSMText(alias, 160) || strings.TrimSpace(alias) == "" {
			return false
		}
	}
	return true
}

func privateOSMBuilding(typ string) bool {
	return slices.Contains([]string{"house", "residential", "apartments", "bungalow", "detached", "semidetached_house", "terrace", "dormitory", "hut", "cabin"}, typ)
}

func compatibleOSMBuilding(typ, kind string) bool {
	switch typ {
	case "yes":
		return true // generic footprint; site scope only, no building claim
	case "hotel":
		return kind == "tourism:hotel" || kind == "tourism:guest_house" || kind == "tourism:hostel"
	case "temple", "shrine":
		return kind == "amenity:place_of_worship"
	case "school":
		return kind == "amenity:school"
	case "retail", "commercial", "supermarket":
		return strings.HasPrefix(kind, "shop:") || slices.Contains([]string{"amenity:restaurant", "amenity:cafe", "amenity:bar", "amenity:fast_food", "amenity:pub", "amenity:pharmacy", "amenity:bank", "amenity:marketplace"}, kind)
	case "public", "civic", "sports_centre":
		return slices.Contains([]string{"amenity:library", "amenity:post_office", "amenity:community_centre", "tourism:museum", "tourism:gallery"}, kind)
	default:
		return false
	}
}

func osmNameMatches(name string, p osmPOI) bool {
	if sameText(name, p.Name) {
		return true
	}
	return slices.ContainsFunc(p.Aliases, func(s string) bool { return sameText(name, s) })
}

var addressNumber = regexp.MustCompile(`^([0-9]+(?:/[0-9]+)?)(?:[,\s]|$)`)

func osmAddressConflict(a, b string) bool {
	x, y := addressNumber.FindStringSubmatch(strings.TrimSpace(a)), addressNumber.FindStringSubmatch(strings.TrimSpace(b))
	// A bare postcode is not a house number.
	return len(x) > 1 && len(y) > 1 && !(len(x[1]) == 5 && strings.TrimSpace(a) == x[1]) &&
		!(len(y[1]) == 5 && strings.TrimSpace(b) == y[1]) && x[1] != y[1]
}

// Look up only exact interior containment. A boundary point is ambiguous;
// no closest-centre or distance fallback is ever used.
func osmFootprints(idx *cityIndex, x, y float64) ([]*Feature, error) {
	all := append([]*Feature(nil), idx.grid[cell{int(math.Floor(x / cellSize)), int(math.Floor(y / cellSize))}]...)
	all = append(all, idx.large...)
	var hits []*Feature
	boundary := false
	for _, f := range all {
		if f.Geometry.Type == "Point" || !f.box.contains(x, y) {
			continue
		}
		g := *f
		if g.bytes > 0 {
			if idx.geometry == nil {
				return nil, errors.New("missing geometry cache")
			}
			g.Geometry.Coordinates = make(json.RawMessage, g.bytes)
			if _, err := idx.geometry.ReadAt(g.Geometry.Coordinates, g.offset); err != nil {
				return nil, err
			}
		}
		if err := g.prepare(); err != nil {
			return nil, err
		}
		onEdge := false
		for _, poly := range g.rings {
			for _, r := range poly {
				for i := 1; i < len(r); i++ {
					ax, ay, bx, by := r[i-1][0], r[i-1][1], r[i][0], r[i][1]
					dx, dy := bx-ax, by-ay
					if math.Hypot(dx, dy) == 0 {
						continue
					}
					if x >= math.Min(ax, bx)-1e-10 && x <= math.Max(ax, bx)+1e-10 && y >= math.Min(ay, by)-1e-10 && y <= math.Max(ay, by)+1e-10 && math.Abs((x-ax)*dy-(y-ay)*dx)/math.Hypot(dx, dy) <= 1e-10 {
						onEdge = true
					}
				}
			}
		}
		if onEdge {
			boundary = true
			hits = append(hits, f)
		} else if g.includes(x, y) {
			hits = append(hits, f)
		}
	}
	// A lone boundary hit must not be treated as interior containment.
	if boundary && len(hits) == 1 {
		return append(hits, hits[0]), nil
	}
	return hits, nil
}

func (m *Map) OSMEnabled() bool { return m != nil && m.osm != nil }
func (m *Map) OSMEnabledForCity(city string) bool {
	if city == "bangkok" {
		return m != nil && m.metro[city] != nil
	}
	return city == "samui" && m.OSMEnabled()
}

// OSMIdentity is used by the optional retrieval adapter. A rejected candidate
// is never promoted to a research anchor.
func (m *Map) OSMIdentity(city, id string) (*OSMIdentity, bool) {
	result, ok := m.OSMDetail(city, id)
	if !ok || result.Decision != "accepted" || city == "samui" && !publicOSMName(result.Name) {
		return nil, false
	}
	result.SiteEvidence = nil // Display evidence must never become AI input.
	return &result, true
}

// OSMDetail is read-only and returns no candidate name on rejected matches.
func (m *Map) OSMDetail(city, id string) (OSMIdentity, bool) {
	if city == "bangkok" {
		d := m.metro[city]
		if d == nil {
			return OSMIdentity{}, false
		}
		f, ok := d.byID(id)
		if !ok {
			return OSMIdentity{}, false
		}
		if f.Properties.SiteIdentity != nil {
			return *f.Properties.SiteIdentity, true
		}
		return OSMIdentity{Scope: "site", Decision: "rejected", Snapshot: d.manifest.Snapshot, Provenance: "osm", Reason: "no_unique_public_poi"}, true
	}
	if !m.OSMEnabled() || city != "samui" {
		return OSMIdentity{}, false
	}
	if _, ok := m.Feature(city, id); !ok {
		return OSMIdentity{}, false
	}
	if result, ok := m.osm.results[id]; ok {
		if result.Decision == "accepted" && !publicOSMName(result.Name) {
			return OSMIdentity{Snapshot: result.Snapshot, Provenance: "osm", Scope: "site", Decision: "rejected", BuildingType: result.BuildingType, Reason: "anonymous_building_label"}, true
		}
		result.Aliases = append([]string(nil), result.Aliases...)
		result.SiteEvidence = reviewedSiteEvidence(city, id, result, m.osm.footprintsSHA256)
		return result, true
	}
	return OSMIdentity{Decision: "rejected", Scope: "site", Snapshot: m.osm.snapshot, Provenance: "osm", Reason: "no_unique_public_poi"}, true
}

// OSMSearch discovers accepted public anchors only, with stable feature IDs;
// it does not populate the legacy building catalog or trigger any AI work.
type OSMSearchResult struct {
	FeatureID string      `json:"feature_id"`
	Identity  OSMIdentity `json:"identity"`
	Lat       float64     `json:"lat"`
	Lon       float64     `json:"lon"`
}

func (m *Map) OSMSearch(city, q string, limit int) []OSMSearchResult {
	if city == "bangkok" && m.metro[city] != nil {
		return m.metro[city].siteSearch(q, limit)
	}
	out := []OSMSearchResult{}
	if !m.OSMEnabled() || city != "samui" || utf8.RuneCountInString(strings.TrimSpace(q)) < 2 {
		return out
	}
	query := searchKey(q)
	if query == "" {
		return out
	}
	type ranked struct {
		r    OSMSearchResult
		rank int
	}
	var candidates []ranked
	for id, x := range m.osm.results {
		if x.Decision != "accepted" || !publicOSMName(x.Name) {
			continue
		}
		rank := 3
		for _, v := range append([]string{x.Name}, x.Aliases...) {
			v = searchKey(v)
			switch {
			case v == query:
				rank = min(rank, 0)
			case strings.HasPrefix(v, query):
				rank = min(rank, 1)
			case strings.Contains(v, query):
				rank = min(rank, 2)
			}
		}
		if rank == 3 {
			continue
		}
		f, ok := m.Feature(city, id)
		if !ok {
			continue
		}
		x.Aliases = append([]string(nil), x.Aliases...)
		x.SiteEvidence = reviewedSiteEvidence(city, id, x, m.osm.footprintsSHA256) // display only; no new aliases
		candidates = append(candidates, ranked{OSMSearchResult{id, x, f.center[1], f.center[0]}, rank})
	}
	slices.SortFunc(candidates, func(a, b ranked) int {
		if a.rank != b.rank {
			return a.rank - b.rank
		}
		if n := strings.Compare(searchKey(a.r.Identity.Name), searchKey(b.r.Identity.Name)); n != 0 {
			return n
		}
		return strings.Compare(a.r.FeatureID, b.r.FeatureID)
	})
	for _, c := range candidates[:min(max(limit, 1), 100, len(candidates))] {
		out = append(out, c.r)
	}
	return out
}
