package citymap

import (
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/houses"
)

// Search uses only imported metadata. A duplicate alias is deliberately not
// resolvable (even if it happens to have a nearer centre).
type searchIndex struct {
	aliases map[string]*Feature
	labels  []searchLabel
}
type searchLabel struct {
	key           string
	suggestion    SearchSuggestion
	name, address string
}

// SearchSuggestion adds a direct map target without changing legacy SPB JSON.
type SearchSuggestion struct {
	houses.Suggestion
	FeatureID string `json:"feature_id"`
	CityID    string `json:"city_id"`
	Name      string `json:"name"`
	Address   string `json:"address"`
}

func searchKey(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }

func buildSearch(idx *cityIndex) *searchIndex {
	s := &searchIndex{aliases: map[string]*Feature{}}
	if idx == nil {
		return s
	}
	composite := func(name, address string) string {
		if name != "" && address != "" && searchKey(name) != searchKey(address) {
			return name + " — " + address
		}
		if name != "" {
			return name
		}
		return address
	}
	for _, f := range idx.features {
		name, address := samuiSearchName(f.Properties.Name), strings.TrimSpace(f.Properties.Address)
		for _, label := range []string{name, address, composite(name, address)} {
			key := searchKey(label)
			if key == "" {
				continue
			}
			if old, exists := s.aliases[key]; exists && old != f {
				s.aliases[key] = nil
			} else {
				s.aliases[key] = f
			}
		}
	}
	for _, f := range idx.features {
		name, address := samuiSearchName(f.Properties.Name), strings.TrimSpace(f.Properties.Address)
		label := composite(name, address)
		key := searchKey(label)
		if key == "" || s.aliases[key] != f || utf8.RuneCountInString(label) > 600 {
			continue
		}
		title, subtitle := name, address
		if title == "" {
			title, subtitle = address, ""
		}
		s.labels = append(s.labels, searchLabel{key: key, name: searchKey(name), address: searchKey(address), suggestion: SearchSuggestion{Suggestion: houses.Suggestion{Type: "house", Title: title, Subtitle: subtitle, Query: label}, FeatureID: f.ID, CityID: "samui", Name: name, Address: address}})
	}
	sort.Slice(s.labels, func(i, j int) bool { return s.labels[i].key < s.labels[j].key })
	return s
}

// Suggest returns at most six distinct resolvable labels. A literal normalized
// prefix has priority over a substring; no model call or fuzzy matching.
func (m *Map) Suggest(city, text string) []SearchSuggestion {
	if d := m.metro[city]; d != nil {
		return d.suggest(text)
	}
	result := []SearchSuggestion{}
	if city != "samui" || m.samuiSearch == nil || utf8.RuneCountInString(text) > 100 {
		return result
	}
	q := searchKey(text)
	if q == "" {
		return result
	}
	for _, prefix := range []bool{true, false} {
		for _, label := range m.samuiSearch.labels {
			starts := strings.HasPrefix(label.name, q) || strings.HasPrefix(label.address, q) || strings.HasPrefix(label.key, q)
			matches := strings.Contains(label.name, q) || strings.Contains(label.address, q) || strings.Contains(label.key, q)
			if matches && starts == prefix {
				result = append(result, label.suggestion)
				if len(result) == 6 {
					return result
				}
			}
		}
	}
	return result
}

// Lookup resolves an exact unique source label (case and whitespace normalized).
// verified facts remain in Detail, with source attribution, not in legacy fields.
func (m *Map) Lookup(city, text string) (Detail, bool) {
	if d := m.metro[city]; d != nil {
		if len([]rune(text)) > 600 {
			return Detail{}, false
		}
		f, ok := d.lookup(text)
		if !ok {
			return Detail{}, false
		}
		return m.canonicalDetail(m.attachPurpose(m.attachPhoto(m.attachMoscowResearch(metroDetail(city, f, d.manifest.Snapshot))))), true
	}
	if city != "samui" || m.samuiSearch == nil || utf8.RuneCountInString(text) > 600 {
		return Detail{}, false
	}
	f := m.samuiSearch.aliases[searchKey(text)]
	if f == nil {
		return Detail{}, false
	}
	return m.Detail(city, f.ID)
}
