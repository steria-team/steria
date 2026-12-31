package citymap

// MoscowPhotoDevAddress is frozen to the five explicitly approved unresolved development targets of
// doc/msk-garden-ring-cohort-100-v1.json (commit 8a1db7b8d4976b90ff45a0a99725b589cd1cac1a).
// No holdout IDs, user strings or arbitrary map locations may authorize spend.
func MoscowPhotoDevAddress(id string) string {
	switch id {
	case "msk-osm-way-31251336":
		return "Дегтярный переулок, 6 с1"
	case "msk-osm-way-39690142":
		return "Казанский переулок, 8"
	case "msk-osm-way-503287431":
		return "улица Малая Молчановка, 7 с4"
	case "msk-osm-relation-15540951":
		return "Глинищевский переулок, 3"
	case "msk-osm-way-31793990":
		return "Печатников переулок, 18 с2"
	}
	return ""
}

// MoscowPhotoExperimentAddress verifies the immutable footprint pack and
// exact original numbered address, rather than accepting newly researched aliases.
func (m *Map) MoscowPhotoExperimentAddress(id string) string {
	if m == nil || m.metro["msk"] == nil || m.metro["msk"].manifest.FootprintsSHA256 != "731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade" {
		return ""
	}
	address := MoscowPhotoDevAddress(id)
	if address == "" {
		return ""
	}
	f, ok := m.Feature("msk", id)
	if !ok || f.Properties.Address != address {
		return ""
	}
	return address
}
