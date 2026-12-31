package citymap

import (
	"net/url"
	"sort"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// Small owner-reviewed exact catalog selections, only already published
// licensed photos. Missing photos remain absent; never start lookup or
// generate a substitute to fill the homepage. SPb legacy feed is untouched.
var existingFeaturedIDs = map[string][]string{
	"msk":     {"msk-osm-relation-3062892", "msk-osm-relation-368313", "msk-osm-relation-2861679", "msk-osm-way-31251336"},
	"bangkok": {"bangkok-osm-way-231293478"},
}

func (m *Map) FeaturedHouses(city string) []houses.House {
	out := []houses.House{}
	ids := append([]string{}, existingFeaturedIDs[city]...)
	var additional []string
	for _, p := range m.curatedLandmarkPins {
		if p.City == city {
			additional = append(additional, p.FeatureID)
		}
	}
	sort.Strings(additional)
	ids = append(ids, additional...)
	seen := map[string]bool{}
	for _, id := range ids {
		if len(out) >= 7 {
			break
		}
		if seen[id] {
			continue
		}
		seen[id] = true
		d, ok := m.Detail(city, id)
		if !ok || d.City != city || d.ID != id || d.PhotoStatus != "ready" {
			continue
		}
		h, ok := d.House.(houses.House)
		if !ok || h.CityID != city || h.FeatureID != id || h.Photo == nil || h.Photo.License == "" || h.Photo.URL == "" || !strings.HasPrefix(h.Photo.URL, houses.PhotoPath) {
			continue
		}
		u, e := url.Parse(h.Photo.Page)
		if e != nil || u.Scheme != "https" || u.User != nil || u.Hostname() == "" || u.Port() != "" || u.RawQuery != "" {
			continue
		}
		out = append(out, h)
	}
	return out
}
