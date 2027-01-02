// Package citymap loads versioned, local map snapshots. No GET fetches external data.
package citymap

import (
	"bufio"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/houses"
)

// Bounds are west, south, east, north in WGS84.
type Bounds [4]float64

func (b Bounds) Valid() bool {
	return b[0] >= -180 && b[2] <= 180 && b[1] >= -90 && b[3] <= 90 && b[0] < b[2] && b[1] < b[3]
}
func (b Bounds) intersects(a Bounds) bool {
	return b[0] <= a[2] && b[2] >= a[0] && b[1] <= a[3] && b[3] >= a[1]
}
func (b Bounds) contains(x, y float64) bool { return x >= b[0] && x <= b[2] && y >= b[1] && y <= b[3] }

type City struct {
	BuildingResearchEnabled bool    `json:"building_research_enabled,omitempty"`
	ID                      string  `json:"id"`
	Name                    string  `json:"name"`
	Lat                     float64 `json:"lat"`
	Lon                     float64 `json:"lon"`
	Zoom                    int     `json:"zoom"`
	Bounds                  Bounds  `json:"bounds"`
	Footprints              bool    `json:"footprints"`
	Coverage                string  `json:"coverage,omitempty"`
	CoverageNote            string  `json:"coverage_note,omitempty"`
	Snapshot                string  `json:"snapshot,omitempty"`
	SiteCount               int     `json:"site_count,omitempty"`
	BuildingCount           int     `json:"building_count,omitempty"`
	ResearchEnabled         *bool   `json:"research_enabled,omitempty"`
	PurposeSearchEnabled    *bool   `json:"purpose_search_enabled,omitempty"`
	AutoPhotoEnabled        *bool   `json:"auto_photo_enabled,omitempty"`
	PhotoSearchEnabled      *bool   `json:"photo_search_enabled,omitempty"`
	IllustrationEnabled     *bool   `json:"illustration_enabled,omitempty"`
}

var cityList = []City{{ID: "spb", Name: "Санкт-Петербург", Lat: 59.9343, Lon: 30.3351, Zoom: 12, Bounds: Bounds{29.3, 59.55, 31.2, 60.30}}, {ID: "samui", Name: "Самуи", Lat: 9.512, Lon: 100.005, Zoom: 12, Bounds: Bounds{99.89, 9.40, 100.13, 9.62}}}

func ValidCity(city string) bool {
	return city == "" || city == "spb" || city == "samui" || MetroCity(city)
}
func CityID(city string) string {
	if city == "" {
		return "spb"
	}
	return city
}

type Geometry struct {
	Type        string          `json:"type"`
	Coordinates json.RawMessage `json:"coordinates"`
}
type Properties struct {
	Name              string            `json:"name,omitempty"`
	Address           string            `json:"address,omitempty"`
	Source            string            `json:"source"`
	HasMeaningfulInfo *bool             `json:"has_meaningful_info,omitempty"`
	HasInfo           bool              `json:"has_info"`
	LegacyID          string            `json:"legacy_id,omitempty"`
	SourceURL         string            `json:"source_url,omitempty"`
	DistrictID        string            `json:"district_id,omitempty"`
	Reported          map[string]Fact   `json:"reported,omitempty"`
	SiteIdentity      *OSMIdentity      `json:"site_identity,omitempty"`
	SiteScope         string            `json:"site_scope,omitempty"`
	SiteReported      map[string]Fact   `json:"site_reported,omitempty"`
	Aliases           []string          `json:"aliases,omitempty"`
	OSMTags           map[string]string `json:"tags,omitempty"` // importer-only; cleared before packing
}
type Feature struct {
	Type          string     `json:"type"`
	ID            string     `json:"id"`
	Geometry      Geometry   `json:"geometry"`
	Properties    Properties `json:"properties"`
	box           Bounds
	center        []float64
	rings         [][][][]float64
	house         *houses.House
	offset        int64
	bytes         int
	metroSnapshot string
}
type FeatureCollection struct {
	Type      string    `json:"type"`
	Features  []Feature `json:"features"`
	Truncated bool      `json:"truncated"`
}
type cell struct{ x, y int }
type cityIndex struct {
	features                 map[string]*Feature
	grid                     map[cell][]*Feature
	large                    []*Feature
	geometry                 *os.File
	spool                    *bufio.Writer
	offset                   int64
	samuiSiteAddressBindings map[string]*samuiReviewedSourceBinding // exact screened site contours only
	reviewedSamuiSource      *samuiReviewedSourceBinding            // one exact reviewed contour, not serialized
	freeTransportSHA256      string                                 // exact validated compressed SPb source used for embedded facts
	freeBindings             map[string]freeSourceBinding           // only individually reviewed overlay features
}
type Map struct {
	curatedLandmarkPins     map[string]curatedLandmarkPin
	curatedLandmarkHouseIDs map[string]string
	viewportFreeKnown       map[string]bool
	unifiedFreeProvider     UnifiedProvider
	unifiedAutoGuard        *aiauto.Guard
	mskPhotoReview          *mskPhotoReview
	unifiedConfigured       bool
	unified                 *UnifiedResearch
	unifiedFreeClaims       UnifiedFreeClaims
	unifiedPaidReady        func() bool
	unifiedOwnerBudget      int
	sharedFeedMu            sync.Mutex
	sharedFeeds             map[string]sharedFeedCache
	cities                  []City
	indexes                 map[string]*cityIndex
	research                *Research
	samuiSearch             *searchIndex
	samuiHouses             map[string]string
	osm                     *osmEnrichment
	metro                   map[string]*diskCity
}

var validID = regexp.MustCompile(`^[A-Za-z0-9:_-]{1,120}$`)

const cellSize = 0.01
const maxFeatures = 500

func cells(b Bounds) (int, int, int, int) {
	return int(math.Floor(b[0] / cellSize)), int(math.Floor(b[1] / cellSize)), int(math.Floor(b[2] / cellSize)), int(math.Floor(b[3] / cellSize))
}

// Load accepts one GeoJSON file per city. Missing files are allowed; malformed
// files are errors so a partially loaded map is never advertised as complete.
func Load(dir string, legacy *houses.Index, cacheDirs ...string) (*Map, error) {
	cache := ""
	if len(cacheDirs) > 0 {
		cache = cacheDirs[0]
	}
	m := &Map{cities: append([]City(nil), cityList...), indexes: map[string]*cityIndex{}}
	var failures []error
	for i := range m.cities {
		c := &m.cities[i]
		idx := newIndex()
		m.indexes[c.ID] = idx
		if dir == "" {
			continue
		}
		path := filepath.Join(dir, c.ID+".geojson")
		if cache != "" {
			if err := idx.openSpool(cache); err != nil {
				failures = append(failures, fmt.Errorf("%s geometry cache: %w", c.ID, err))
				if c.ID == "spb" && legacy != nil {
					addLegacy(c, idx, legacy)
				}
				continue
			}
		}
		file, err := os.Open(path)
		if os.IsNotExist(err) {
			file, err = os.Open(path + ".gz")
			if err == nil {
				var compressed io.Reader = file
				compressedHash := sha256.New()
				if c.ID == "spb" || c.ID == "samui" {
					compressed = io.TeeReader(file, compressedHash)
				}
				var stream *gzip.Reader
				stream, err = gzip.NewReader(compressed)
				if err == nil {
					err = readFeatures(stream, c, idx, legacy)
					stream.Close()
					if err == nil && (c.ID == "spb" || c.ID == "samui") {
						// Hash the exact transport while the existing decoder reads.
						idx.freeTransportSHA256 = hex.EncodeToString(compressedHash.Sum(nil))
					}
				}
				file.Close()
			}
		} else if err == nil {
			err = readFeatures(file, c, idx, legacy)
			file.Close()
		}
		if err == nil && idx.spool != nil {
			err = idx.spool.Flush()
			idx.spool = nil
		}
		if err != nil && idx.geometry != nil {
			idx.geometry.Close()
			idx.geometry = nil
			idx.spool = nil
		}
		if err != nil && !os.IsNotExist(err) {
			failures = append(failures, fmt.Errorf("%s: %w", c.ID, err))
			idx = newIndex()
			m.indexes[c.ID] = idx
			c.Footprints = false
		}
		if c.ID == "spb" && legacy != nil {
			addLegacy(c, idx, legacy)
		}
	}
	m.samuiSearch = buildSearch(m.indexes["samui"])
	m.samuiHouses = make(map[string]string)
	if idx := m.indexes["samui"]; idx != nil {
		for id := range idx.features {
			h := houses.House{CityID: "samui", FeatureID: id}
			m.samuiHouses[h.ID()] = id
		}
	}
	return m, errors.Join(failures...)
}

// Spool validated geometry to an unlinked file. Only metadata, grid and offsets
// remain resident; concurrent ReadAt calls never seek shared file state.
func (idx *cityIndex) openSpool(dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".map-geometry-")
	if err != nil {
		return err
	}
	if err := os.Remove(f.Name()); err != nil {
		f.Close()
		return err
	}
	idx.geometry = f
	idx.spool = bufio.NewWriterSize(f, 64<<10)
	return nil
}
func (m *Map) Close() {
	if m.mskPhotoReview != nil {
		m.mskPhotoReview.close()
	}
	if m.unified != nil {
		m.unified.close()
	}
	if m.unifiedAutoGuard != nil {
		m.unifiedAutoGuard.Close()
	}
	for _, d := range m.metro {
		d.close()
	}
	for _, idx := range m.indexes {
		if idx.geometry != nil {
			idx.geometry.Close()
		}
	}
}
func newIndex() *cityIndex {
	return &cityIndex{features: map[string]*Feature{}, grid: map[cell][]*Feature{}}
}
func addLegacy(c *City, idx *cityIndex, legacy *houses.Index) {
	linked := map[string]bool{}
	for _, f := range idx.features {
		if f.house != nil {
			linked[f.house.ID()] = true
		}
	}
	legacy.EachMapPoint(func(h *houses.House) {
		if !c.Bounds.contains(*h.Lon, *h.Lat) || linked[h.ID()] {
			return
		}
		id := "spb-legacy-" + h.ID()
		if idx.features[id] != nil {
			return
		}
		coordinates, _ := json.Marshal([]float64{*h.Lon, *h.Lat})
		f := &Feature{Type: "Feature", ID: id, Geometry: Geometry{Type: "Point", Coordinates: coordinates}, Properties: Properties{Name: h.Name, Address: h.Address, Source: "how-old-is-this.house", SourceURL: "https://kontikimaps.ru/how-old/cities250/datasets/", HasInfo: true, LegacyID: h.ID()}, house: h}
		if f.prepare() == nil {
			idx.add(f)
		}
	})
}
func (idx *cityIndex) add(f *Feature) {
	idx.features[f.ID] = f
	x, y, X, Y := cells(f.box)
	if (X-x+1)*(Y-y+1) > 256 {
		idx.large = append(idx.large, f)
		return
	}
	for i := x; i <= X; i++ {
		for j := y; j <= Y; j++ {
			idx.grid[cell{i, j}] = append(idx.grid[cell{i, j}], f)
		}
	}
}

// Decode each feature separately: a regional snapshot can contain hundreds
// of thousands of buildings; the decoder must not hold one giant JSON value.
func readFeatures(reader io.Reader, c *City, idx *cityIndex, legacy *houses.Index) error {
	decoder := json.NewDecoder(io.LimitReader(reader, 256<<20))
	token, err := decoder.Token()
	if err != nil || token != json.Delim('{') {
		return fmt.Errorf("invalid GeoJSON object")
	}
	typ := ""
	seen := false
	count := 0
	for decoder.More() {
		token, err = decoder.Token()
		if err != nil {
			return err
		}
		switch token {
		case "type":
			if err := decoder.Decode(&typ); err != nil {
				return err
			}
		case "features":
			if seen {
				return fmt.Errorf("duplicate features")
			}
			seen = true
			token, err = decoder.Token()
			if err != nil || token != json.Delim('[') {
				return fmt.Errorf("invalid features")
			}
			for decoder.More() {
				var f Feature
				var reviewedLegacyID string // transient exact source binding, never indexed
				if c.ID == "samui" {
					// Keep the existing public Feature schema. The reviewed
					// contour alone retains its raw immutable source ID/version.
					var raw samuiReviewedInputFeature
					if err := decoder.Decode(&raw); err != nil {
						return err
					}
					f = raw.Feature
					f.Properties = raw.Properties.Properties
					if f.ID == samuiReviewedPagodaID {
						idx.reviewedSamuiSource = raw.reviewedSource()
					}
					if _, reviewed := reviewedSamuiSiteAddress(f.ID); reviewed {
						if idx.samuiSiteAddressBindings == nil {
							idx.samuiSiteAddressBindings = make(map[string]*samuiReviewedSourceBinding)
						}
						idx.samuiSiteAddressBindings[f.ID] = raw.reviewedSource()
					}
				} else if c.ID == "spb" {
					var raw freeInputFeature
					if err := decoder.Decode(&raw); err != nil {
						return err
					}
					f = raw.Feature
					f.Properties = raw.Properties.Properties
					reviewedLegacyID = raw.reviewedSingerLegacyID()
					if _, reviewed := freeBuildingOverlay.byFeature[c.ID+"/"+f.ID]; reviewed {
						if binding, ok := raw.freeSource(); ok {
							if idx.freeBindings == nil {
								idx.freeBindings = make(map[string]freeSourceBinding)
							}
							idx.freeBindings[f.ID] = binding
						}
					}
				} else if err := decoder.Decode(&f); err != nil {
					return err
				}
				count++
				if count > 500000 {
					return fmt.Errorf("too many features")
				}
				if err := acceptFeature(&f, c, idx, legacy, reviewedLegacyID); err != nil {
					return err
				}
			}
			token, err = decoder.Token()
			if err != nil || token != json.Delim(']') {
				return fmt.Errorf("unterminated features")
			}
		default:
			var discard json.RawMessage
			if err := decoder.Decode(&discard); err != nil {
				return err
			}
		}
	}
	token, err = decoder.Token()
	if err != nil || token != json.Delim('}') || typ != "FeatureCollection" || !seen {
		return fmt.Errorf("invalid feature collection")
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return fmt.Errorf("trailing data in snapshot")
	}
	return nil
}
func acceptFeature(f *Feature, c *City, idx *cityIndex, legacy *houses.Index, reviewedLegacyID string) error {
	if f.Type != "Feature" || !validID.MatchString(f.ID) || !(strings.HasPrefix(f.ID, c.ID+":") || strings.HasPrefix(f.ID, c.ID+"-")) || idx.features[f.ID] != nil {
		return fmt.Errorf("invalid or duplicate feature id %q", f.ID)
	}
	if f.Properties.SourceURL != "" {
		u, err := url.Parse(f.Properties.SourceURL)
		if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil {
			return fmt.Errorf("invalid source URL")
		}
	}
	if f.Properties.Source == "" {
		return fmt.Errorf("feature %s has no source", f.ID)
	}
	if len(f.Properties.Name) > 4096 || len(f.Properties.Address) > 4096 {
		return fmt.Errorf("feature metadata too long")
	}
	if err := f.prepare(); err != nil {
		return fmt.Errorf("feature %s: %w", f.ID, err)
	}
	if !c.Bounds.intersects(f.box) || !c.Bounds.contains(f.center[0], f.center[1]) {
		return nil
	}
	if f.Geometry.Type != "Point" {
		c.Footprints = true
	}
	f.Properties.HasInfo = false
	// Explicit links and exact addresses are checked against the old immutable
	// dataset; never attach a nearby house based merely on distance.
	if c.ID == "spb" && legacy != nil {
		var h houses.House
		var ok bool
		if reviewedLegacyID == singerLegacyID {
			h, ok = legacy.ByID(singerLegacyID)
			ok = ok && singerLegacyMatches(h)
		} else if f.Properties.LegacyID != "" {
			h, ok = legacy.ByID(f.Properties.LegacyID)
		} else if f.Properties.Address != "" {
			h, ok = legacy.Find(f.Properties.Address)
			ok = ok && sameText(h.Address, f.Properties.Address)
		}
		if ok && h.Lat != nil && h.Lon != nil && f.includes(*h.Lon, *h.Lat) && (reviewedLegacyID == singerLegacyID && h.ID() == singerLegacyID || sameText(h.Address, f.Properties.Address) || sameText(h.Name, f.Properties.Name) || f.Properties.LegacyID == h.ID() && f.Geometry.Type == "Point" && *h.Lat == f.center[1] && *h.Lon == f.center[0]) {
			f.house = &h
			f.Properties.LegacyID = h.ID()
			f.Properties.HasInfo = true
		} else {
			f.Properties.LegacyID = ""
		}
	} else {
		f.Properties.LegacyID = ""
	}

	f.rings = nil // only the raw GeoJSON is needed after validating / linking.
	if idx.spool != nil {
		f.offset = idx.offset
		f.bytes = len(f.Geometry.Coordinates)
		if _, err := idx.spool.Write(f.Geometry.Coordinates); err != nil {
			return err
		}
		idx.offset += int64(f.bytes)
		f.Geometry.Coordinates = nil
	}
	idx.add(f)
	return nil
}
func sameText(a, b string) bool {
	return a != "" && b != "" && strings.EqualFold(strings.Join(strings.Fields(a), " "), strings.Join(strings.Fields(b), " "))
}
func (f *Feature) prepare() error {
	f.box = Bounds{180, 90, -180, -90}
	n := 0
	add := func(p []float64) error {
		if len(p) != 2 || math.Abs(p[0]) > 180 || math.Abs(p[1]) > 90 || math.IsNaN(p[0]) || math.IsNaN(p[1]) {
			return fmt.Errorf("invalid position")
		}
		n++
		if n > 12000 {
			return fmt.Errorf("too many positions")
		}
		f.box[0] = math.Min(f.box[0], p[0])
		f.box[1] = math.Min(f.box[1], p[1])
		f.box[2] = math.Max(f.box[2], p[0])
		f.box[3] = math.Max(f.box[3], p[1])
		return nil
	}
	switch f.Geometry.Type {
	case "Point":
		if err := json.Unmarshal(f.Geometry.Coordinates, &f.center); err != nil {
			return err
		}
		return add(f.center)
	case "Polygon":
		var p [][][]float64
		if err := json.Unmarshal(f.Geometry.Coordinates, &p); err != nil {
			return err
		}
		f.rings = [][][][]float64{p}
	case "MultiPolygon":
		if err := json.Unmarshal(f.Geometry.Coordinates, &f.rings); err != nil {
			return err
		}
	default:
		return fmt.Errorf("unsupported geometry")
	}
	if len(f.rings) == 0 {
		return fmt.Errorf("empty geometry")
	}
	for _, p := range f.rings {
		if len(p) == 0 {
			return fmt.Errorf("empty polygon")
		}
		for _, r := range p {
			if len(r) < 4 {
				return fmt.Errorf("short ring")
			}
			for _, pt := range r {
				if err := add(pt); err != nil {
					return err
				}
			}
			if r[0][0] != r[len(r)-1][0] || r[0][1] != r[len(r)-1][1] {
				return fmt.Errorf("open ring")
			}
		}
	}
	f.center = []float64{(f.box[0] + f.box[2]) / 2, (f.box[1] + f.box[3]) / 2}
	return nil
}
func (f *Feature) includes(x, y float64) bool {
	if !f.box.contains(x, y) {
		return false
	}
	if f.Geometry.Type == "Point" {
		return f.center[0] == x && f.center[1] == y
	}
	rings := f.rings
	if len(rings) == 0 {
		if f.Geometry.Type == "Polygon" {
			var p [][][]float64
			if json.Unmarshal(f.Geometry.Coordinates, &p) != nil {
				return false
			}
			rings = [][][][]float64{p}
		} else if json.Unmarshal(f.Geometry.Coordinates, &rings) != nil {
			return false
		}
	}
	for _, p := range rings {
		if !inside(p[0], x, y) {
			continue
		}
		hole := false
		for _, r := range p[1:] {
			hole = hole || inside(r, x, y)
		}
		if !hole {
			return true
		}
	}
	return false
}
func inside(r [][]float64, x, y float64) bool {
	v := false
	for i, j := 0, len(r)-1; i < len(r); j, i = i, i+1 {
		a, b := r[i], r[j]
		if (a[1] > y) != (b[1] > y) && x < (b[0]-a[0])*(y-a[1])/(b[1]-a[1])+a[0] {
			v = !v
		}
	}
	return v
}
func (m *Map) Cities() []City {
	result := append([]City(nil), m.cities...)
	for i := range result {
		result[i].BuildingResearchEnabled = m.unifiedConfigured
		if licensedCity(result[i].ID) {
			enabled := m.research != nil && m.research.photoBackfill
			purposeEnabled := enabled && m.research.purposeEnabled && !(result[i].ID == "msk" && m.research.moscowEnabled)
			if result[i].ID == "msk" && enabled && m.research.moscowEnabled {
				on := true
				result[i].ResearchEnabled = &on
			}
			result[i].PurposeSearchEnabled = &purposeEnabled
			autoEnabled := enabled && autoPhotoEnabled()
			result[i].AutoPhotoEnabled = &autoEnabled
			result[i].PhotoSearchEnabled = &enabled
			result[i].IllustrationEnabled = &enabled
			if result[i].ID == NYCCityID {
				off := false
				result[i].ResearchEnabled = &off
				result[i].PurposeSearchEnabled = &off
				result[i].AutoPhotoEnabled = &off
			}
		}
	}
	return result
}
func (m *Map) Features(city string, b Bounds, zoom int) FeatureCollection {
	if d := m.metro[city]; d != nil {
		r := d.features(b, zoom, true)
		m.markViewportInfo(city, &r)
		return r
	}
	r := FeatureCollection{Type: "FeatureCollection", Features: []Feature{}}
	idx := m.indexes[CityID(city)]
	if idx == nil || zoom < 15 {
		return r
	}
	x, y, X, Y := cells(b)
	if (X-x+1)*(Y-y+1) > 500 || b[2]-b[0] > 0.2 || b[3]-b[1] > 0.2 {
		r.Truncated = true
		return r
	}
	found := map[string]*Feature{}
	add := func(f *Feature) {
		if len(found) >= 5000 {
			r.Truncated = true
			return
		}
		if f.box.intersects(b) {
			found[f.ID] = f
		}
	}
	for i := x; i <= X; i++ {
		for j := y; j <= Y; j++ {
			for _, f := range idx.grid[cell{i, j}] {
				add(f)
			}
		}
	}
	for _, f := range idx.large {
		add(f)
	}
	ids := make([]string, 0, len(found))
	for id := range found {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		a, b := found[ids[i]], found[ids[j]]
		if (a.Geometry.Type == "Point") != (b.Geometry.Type == "Point") {
			return a.Geometry.Type != "Point"
		}
		return ids[i] < ids[j]
	})
	r.Truncated = r.Truncated || len(ids) > maxFeatures
	size := 0
	for _, id := range ids[:min(maxFeatures, len(ids))] {
		candidate := found[id]
		size += len(candidate.Geometry.Coordinates) + candidate.bytes + len(candidate.Properties.Address) + len(candidate.Properties.Name) + 512
		if size > 2<<20 {
			r.Truncated = true
			break
		}
		f := *found[id]
		if f.bytes > 0 {
			if idx.geometry == nil {
				r.Truncated = true
				continue
			}
			f.Geometry.Coordinates = make(json.RawMessage, f.bytes)
			if _, err := idx.geometry.ReadAt(f.Geometry.Coordinates, f.offset); err != nil {
				r.Truncated = true
				continue
			}
		}
		if m.research != nil && m.research.hasFacts(city, id) {
			f.Properties.HasInfo = true
		}
		r.Features = append(r.Features, f)
	}
	m.markViewportInfo(CityID(city), &r)
	return r
}
func (m *Map) Feature(city, id string) (*Feature, bool) {
	if d := m.metro[city]; d != nil {
		return d.byID(id)
	}
	idx := m.indexes[CityID(city)]
	if idx == nil {
		return nil, false
	}
	f, ok := idx.features[id]
	return f, ok
}
