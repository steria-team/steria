package citymap

import "github.com/steria-team/steria/internal/houses"

// ApproximateCandidate uses the existing exact building identity gate without
// requiring a photograph. Site-only aliases and ambiguous contour labels do
// not authorize a new text illustration.
func (m *Map) ApproximateCandidate(d Detail) (houses.House, bool) {
	h, ok := d.House.(houses.House)
	if !ok || !licensedCity(d.City) || h.CityID != d.City || h.FeatureID != d.ID {
		return h, false
	}
	if d.City == NYCCityID && !NYCPaidDrawingsEnabled() {
		h.ApproximateIdentity = false
		h.ApproximateBlockReason = "city_research_not_enabled"
		return h, true
	}
	req, reason := m.photoIdentity(d)
	h.ApproximateIdentity = reason == "" && req.Scope == "building" && req.ID == d.ID && req.City == d.City
	h.ApproximateBlockReason = reason
	return h, true
}

func (m *Map) ApproximateHouse(city, feature, id string) (houses.House, bool) {
	if !licensedCity(city) || feature == "" || id == "" {
		return houses.House{}, false
	}
	d, ok := m.Detail(city, feature)
	if !ok {
		return houses.House{}, false
	}
	h, ok := m.ApproximateCandidate(d)
	return h, ok && h.ID() == id
}
