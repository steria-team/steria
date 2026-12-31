package citymap

// Fixed development ranks 16–19 from the Garden Ring cohort at
// 8a1db7b8d4976b90ff45a0a99725b589cd1cac1a. Not a holdout evaluation.
func MoscowSmartDevAddress(id string) string {
	switch id {
	case "msk-osm-way-48287945":
		return "1-й Новокузнецкий переулок, 1"
	case "msk-osm-way-51259124":
		return "улица Рождественка, 20/8 с1"
	case "msk-osm-way-34319966":
		return "улица Спиридоновка, 10"
	case "msk-osm-way-40445939":
		return "улица Воронцово Поле, 3 с3"
	}
	return ""
}

func (m *Map) MoscowSmartExperimentAddress(id string) string {
	if m == nil || m.metro["msk"] == nil || m.metro["msk"].manifest.FootprintsSHA256 != "731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade" {
		return ""
	}
	address := MoscowSmartDevAddress(id)
	if address == "" {
		return ""
	}
	f, ok := m.Feature("msk", id)
	if !ok || f.Properties.Address != address {
		return ""
	}
	return address
}
