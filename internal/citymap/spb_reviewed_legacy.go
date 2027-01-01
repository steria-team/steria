package citymap

import "github.com/steria-team/steria/internal/houses"

// The SPb map snapshot of 2026-12-29 has this one reviewed, exact physical
// building. Its OSM address puts the number first and includes a postal code,
// while the immutable legacy record includes the city and литера А. They are
// not sameText and must not loosen the generic address matcher to be linked.
//
// Identity evidence: original OSM way/102305449 v12, Wikidata Q737377,
// exact original polygon digest and the existing legacy house point strictly
// inside that polygon (no other source contour contains the point). The city
// administration confirms the address and building identity/history:
// https://www.gov.spb.ru/gov/otrasl/press/current_activities/cooperation_information/
// No facts or media are copied from OSM or this page; the existing legacy
// record remains the sole source for that card.
const (
	singerFeatureID     = "spb-osm-way-102305449"
	singerLegacyID      = "7fd8c1b7e10cc830"
	singerOSMName       = "Дом Зингера"
	singerOSMAddress    = "28, Невский проспект, 191186"
	singerOSMURL        = "https://www.openstreetmap.org/way/102305449"
	singerLegacyName    = "Дом компании \"Зингер\" - Дом книги"
	singerLegacyAddress = "г.Санкт-Петербург, Невский проспект, дом 28, литера А"
	singerGeometrySHA   = "25a4c741fd96355cfd24b535d1535967c7535e209496514fe84e993cea1c67b4"
)

// Called only for the original SPb input before geometry is spooled. Never
// serialize a reviewed binding or accept one from a client-provided JSON field.
func (raw freeInputFeature) reviewedSingerLegacyID() string {
	p := raw.Properties
	if raw.ID != singerFeatureID || p.LegacyID != "" ||
		p.Source != "OpenStreetMap" || p.SourceURL != singerOSMURL ||
		p.Name != singerOSMName || p.Address != singerOSMAddress ||
		raw.Geometry.Type != "Polygon" || freeGeometryDigest(raw.Geometry) != singerGeometrySHA {
		return ""
	}
	b, ok := raw.freeSource()
	if !ok || b.ID != "way/102305449" || b.Version != 12 || b.QID != "Q737377" {
		return ""
	}
	return singerLegacyID
}

func singerLegacyMatches(h houses.House) bool {
	return h.ID() == singerLegacyID && h.Address == singerLegacyAddress &&
		h.Name == singerLegacyName && h.Lat != nil && h.Lon != nil &&
		*h.Lat == 59.935859 && *h.Lon == 30.32587
}
