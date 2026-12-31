package houses

import (
	"bytes"
	"cmp"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

//go:embed dataset/spb_houses.csv.gz
var data []byte

type ResearchSource struct {
	URL        string `json:"url"`
	Title      string `json:"title,omitempty"`
	SourceID   string `json:"source_id,omitempty"`
	Match      string `json:"match,omitempty"`
	License    string `json:"license,omitempty"`
	LicenseURL string `json:"license_url,omitempty"`
	Snapshot   string `json:"snapshot,omitempty"`
}
type ResearchFact struct {
	Value      string         `json:"value"`
	Source     ResearchSource `json:"source"`
	CheckedAt  string         `json:"checked_at"`
	Confidence string         `json:"confidence,omitempty"`
	Verified   *bool          `json:"verified,omitempty"`
	Evidence   string         `json:"evidence,omitempty"`
	Precision  string         `json:"precision,omitempty"`
}

// IsVerified treats records written before provenance was introduced as
// verified. An explicit ai_found or false always wins over legacy defaults.
func (f ResearchFact) IsVerified() bool {
	return (f.Confidence == "" || f.Confidence == "verified") && (f.Verified == nil || *f.Verified)
}
func (f ResearchFact) WithProvenance(verified bool) ResearchFact {
	f.Verified = &verified
	if verified {
		f.Confidence = "verified"
		f.Evidence = "exact_excerpt"
	} else {
		f.Confidence = "ai_found"
		f.Evidence = "citation_identity_match"
	}
	return f
}

type House struct {
	BuildingFacts   map[string]BuildingFact `json:"building_facts,omitempty"`
	SiteScope       string                  `json:"site_scope,omitempty"`
	SiteInfo        map[string]ResearchFact `json:"site_info,omitempty"`
	ResearchInfo    map[string]ResearchFact `json:"research_info,omitempty"`
	ResearchSources []ResearchSource        `json:"research_sources,omitempty"`
	// City and feature identify a mapped non-SPB building, independently of its evolving facts.
	DistrictID string  `json:"district_id,omitempty"`
	CityID     string  `json:"city_id,omitempty"`
	FeatureID  string  `json:"feature_id,omitempty"`
	Address    string  `json:"r_adress"`
	Name       string  `json:"r_name"`
	Architect  *string `json:"r_architect"`
	Style      *string `json:"r_style"`
	Years      *string `json:"r_years_string"`
	// Centre of the building outline; nil when the dataset has none.
	Lat *float64 `json:"lat"`
	Lon *float64 `json:"lon"`
	// Left out when no free photo of the house is known.
	Photo          *Photo          `json:"photo,omitempty"`
	PhotoReference *PhotoReference `json:"photo_reference,omitempty"`
	// Path of a drawing by an AI, set by the server when it can draw.
	Illustration                        string `json:"illustration,omitempty"`
	IllustrationBeta                    string `json:"illustration_beta,omitempty"`
	IllustrationApproximate             string `json:"illustration_approximate,omitempty"`
	IllustrationApproximateStory        string `json:"illustration_approximate_story,omitempty"`
	IllustrationApproximateAvailable    *bool  `json:"illustration_approximate_available,omitempty"`
	IllustrationApproximateReason       string `json:"illustration_approximate_reason,omitempty"`
	IllustrationApproximateGeometryOnly bool   `json:"illustration_approximate_geometry_only,omitempty"`
	IllustrationApproximateGeometry     string `json:"illustration_approximate_geometry,omitempty"`
	ApproximateIdentity                 bool   `json:"-"`
	// Server-derived exact local footprint/catalog proof; never accepted from JSON.
	ApproximateGeometry       string          `json:"-"`
	ApproximateFingerprint    string          `json:"-"`
	ApproximateGeometrySource *ResearchSource `json:"-"`
	AutoApproximateEligible   bool            `json:"-"`

	ApproximateBlockReason string `json:"-"`
	// Left out when unknown.
	Purpose *Purpose `json:"purpose,omitempty"`
	// Path to ask an AI for the present purpose, set by the server when it is
	// unknown and nobody has asked yet.
	PurposeURL string `json:"purpose_url,omitempty"`
}

type entry struct {
	address
	house House
}

type Index struct {
	byWord        map[string][]*entry
	entries       []*entry
	latitudeBands map[int][]int
	suggest       suggester
	photos        map[string]*Photo
	byID          map[string]*entry
	// By architectKey.
	byArchitect map[string][]*entry
}

func Load() (*Index, error) {
	stream, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	photos, err := loadPhotos()
	if err != nil {
		return nil, err
	}
	return readIndex(stream, photos)
}

func readIndex(source io.Reader, photos map[string]*Photo) (*Index, error) {
	reader := csv.NewReader(source)
	reader.ReuseRecord = true
	header, err := reader.Read()
	if err != nil {
		return nil, fmt.Errorf("read header: %w", err)
	}
	if !slices.Equal(header, []string{"r_adress", "r_name", "r_architect", "r_style", "r_years_string", "lat", "lon"}) {
		return nil, errors.New("unexpected house dataset columns")
	}
	index := &Index{byWord: make(map[string][]*entry), photos: make(map[string]*Photo, len(photos)), byID: make(map[string]*entry), byArchitect: make(map[string][]*entry)}
	index.latitudeBands = make(map[int][]int)
	for _, photo := range photos {
		index.photos[photo.ID] = photo
	}
	for {
		row, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("read house: %w", err)
		}
		parsed, ok := parse(normalizeText(row[0]))
		if !ok {
			continue
		}
		item := &entry{parsed, House{
			Address: row[0], Name: row[1], Architect: optional(row[2]),
			Style: optional(row[3]), Years: optional(row[4]),
			Lat: coordinate(row[5]), Lon: coordinate(row[6]),
			Photo: photos[photoKey(row[0], row[5], row[6])],
		}}
		// Apply documented local corrections before building all lookup indexes.
		completeArchitect(&item.house)
		if point, ok := item.point(); ok {
			band := latitudeBand(point.Lat)
			index.latitudeBands[band] = append(index.latitudeBands[band], len(index.entries))
		}
		index.entries = append(index.entries, item)
		index.addArchitects(item)
		if id := item.house.ID(); index.byID[id] == nil {
			index.byID[id] = item
		}
		for _, word := range parsed.street {
			index.byWord[word] = append(index.byWord[word], item)
		}
	}
	if len(index.byWord) == 0 {
		return nil, errors.New("no searchable houses in dataset")
	}
	index.suggest = newSuggester(index.entries)
	return index, nil
}

func optional(value string) *string {
	if value == "" {
		return nil
	}
	return &value
}

func coordinate(value string) *float64 {
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		return nil
	}
	return &number
}

// ID names the house in the API. It stays the same while the address and the
// coordinates in the dataset do.
func (house House) ID() string {
	if (house.CityID == "samui" || house.CityID == "msk" || house.CityID == "bangkok" || house.CityID == "nyc") && house.FeatureID != "" {
		sum := sha256.Sum256([]byte(house.CityID + "/" + house.FeatureID))
		return house.CityID + "-" + hex.EncodeToString(sum[:8])
	}
	text := house.Address
	if house.Lat != nil && house.Lon != nil {
		text += fmt.Sprintf("|%f|%f", *house.Lat, *house.Lon)
	}
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:8])
}

// ByID returns the house with the given ID.
func (index *Index) ByID(id string) (House, bool) {
	item, ok := index.byID[id]
	if !ok {
		return House{}, false
	}
	return item.house, true
}

// Photo returns the photo with the given ID.
func (index *Index) Photo(id string) (*Photo, bool) {
	photo, ok := index.photos[id]
	return photo, ok
}

func (index *Index) Find(text string) (House, bool) {
	item := index.findEntry(text)
	if item == nil {
		return House{}, false
	}
	return item.house, true
}

func (index *Index) findEntry(text string) *entry {
	item := index.find(text, text)
	if item == nil {
		if normalized := normalizeText(text); normalized != text {
			return index.find(normalized, text)
		}
	}
	return item
}

func (index *Index) find(text, original string) *entry {
	query, ok := parse(text)
	if !ok {
		return nil
	}
	candidates := index.byWord[query.street[0]]
	for _, word := range query.street[1:] {
		if matches := index.byWord[word]; len(matches) < len(candidates) {
			candidates = matches
		}
	}

	best, ambiguous := selectHouse(original, query, candidates)
	if best == nil && query.letter == "" && !numeric(query.number) {
		_, size := utf8.DecodeLastRuneInString(query.number)
		split := len(query.number) - size
		query.number, query.letter = query.number[:split], query.number[split:]
		best, ambiguous = selectHouse(original, query, candidates)
	}
	if best == nil || ambiguous {
		return nil
	}
	return best
}

func selectHouse(text string, query address, candidates []*entry) (*entry, bool) {
	var best *entry
	ambiguous := false
	for _, candidate := range candidates {
		if !candidate.matches(query) {
			continue
		}
		if exactAddress(text, candidate.house.Address) {
			return candidate, false
		}
		if best == nil || candidate.compareMatch(best, query) < 0 {
			best, ambiguous = candidate, false
		} else if candidate.compareMatch(best, query) == 0 {
			if best.kind != candidate.kind || !slices.Equal(best.street, candidate.street) {
				ambiguous = true
			} else if candidate.preferredTo(best) {
				best = candidate
			}
		}
	}
	return best, ambiguous
}

func exactAddress(query, address string) bool {
	if len(query) < len(address) || !strings.EqualFold(query[:len(address)], address) {
		return false
	}
	suffix := query[len(address):]
	return suffix == "" || strings.HasPrefix(suffix, ",") && len(addressTokens(suffix)) == 0
}

func (item *entry) compareMatch(other *entry, query address) int {
	if item.number != other.number {
		switch query.number {
		case item.number:
			return -1
		case other.number:
			return 1
		}
	}
	return cmp.Compare(len(item.street), len(other.street))
}

func (actual address) matches(query address) bool {
	primary, _, _ := strings.Cut(actual.number, "/")
	if query.number != actual.number && query.number != primary {
		return false
	}
	if query.kind != "" && actual.kind != query.kind ||
		query.building != "" && actual.building != query.building ||
		query.section != "" && actual.section != query.section ||
		query.letter != "" && actual.letter != query.letter {
		return false
	}
	for _, word := range query.street {
		if !slices.Contains(actual.street, word) {
			return false
		}
	}
	return true
}

func (item *entry) preferredTo(other *entry) bool {
	if item.building != other.building {
		return item.building < other.building
	}
	if item.section != other.section {
		return item.section < other.section
	}
	if (item.house.Architect == nil) != (other.house.Architect == nil) {
		return item.house.Architect != nil
	}
	if (item.house.Name == "") != (other.house.Name == "") {
		return item.house.Name != ""
	}
	if item.letter != other.letter {
		return item.letter < other.letter
	}
	return item.house.Address < other.house.Address
}

// EachMapPoint visits immutable legacy records with coordinates. The callback
// must not modify the record. This avoids copying the full dataset for a map.
func (index *Index) EachMapPoint(visit func(*House)) {
	for _, item := range index.byID {
		if item.house.Lat != nil && item.house.Lon != nil {
			visit(&item.house)
		}
	}
}

// MapHouseID distinguishes map-scoped IDs from the legacy address hash.
func MapHouseID(id string) bool {
	return strings.HasPrefix(id, "samui-") || strings.HasPrefix(id, "msk-") || strings.HasPrefix(id, "bangkok-") || strings.HasPrefix(id, "nyc-")
}

// RequiresLicensedPhoto tells the buildings of the map cities from those of the
// old Petersburg dataset. The name is historical: no photo is required.
func (house House) RequiresLicensedPhoto() bool {
	return house.CityID == "samui" || house.CityID == "msk" || house.CityID == "bangkok" || house.CityID == "nyc"
}
