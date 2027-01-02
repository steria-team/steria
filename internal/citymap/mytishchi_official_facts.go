package citymap

import "github.com/steria-team/steria/internal/houses"

// Five individually approved official-source observations (02.01.2027).
// Raw OSM pack and all other data remain immutable. No live source calls.
// Evidence snapshot SHA256 ba60e62d3587023da73dcc1f9342216b230ddfa0ec958743e222217140475463.
const mytishchiOfficialMunicipalURL = "https://mytyshi.ru/files/2026/10/28/%D0%9F%D0%BE%D1%81%D1%82%D0%B0%D0%BD%D0%BE%D0%B2%D0%BB%D0%B5%D0%BD%D0%B8%D0%B5%20%D0%BF%D0%BE%20%D0%BF%D1%80%D0%BE%D0%B3%D0%BD%D0%BE%D0%B7%D1%83%20%20_3642_%D0%BE%D1%82_23.10.2026.pdf"
const mytishchiOfficialPermitsURL = "https://minzhil.mosreg.ru/download/document/16260652"

type mytishchiOfficialPin struct {
	address, rawName, geometrySHA256, sourceURL string
	field, precision                            string
	sources                                     []Source
}

var mytishchiOfficialPins = map[string]mytishchiOfficialPin{
	"msk-osm-way-1378186969": {
		address: "Мытищи, улица Стрельбище Динамо, 5", rawName: "", geometrySHA256: "9d8afbf23181a6e1c3f3f9c0dcbb4b6beac62e475bd827278615b074f2e75794", sourceURL: "https://www.openstreetmap.org/way/1378186969",
		field: "years", precision: "source_building_year", sources: []Source{
			{URL: "https://mytyshi.ru/files/2025/07/25/2025.07.25_Rodniki_-29%D1%81%D0%B0%D0%B9%D1%82.pdf", Title: "Родники: 25.07.2025 завершающие работы, школа на 1100 мест; с. 2", SourceID: "rodniki-2025-07-25/p2", Match: "exact_address_geometry", Snapshot: "2025-07-25"},
			{URL: mytishchiOfficialMunicipalURL, Title: "Отчёт №3642, с. 11: школа №9, корпус 2, введена в 2025; адрес Стрельбище Динамо, стр. 5 — муниципальный справочник", SourceID: "3642-2026-10-23/p11/school9", Match: "exact_address_geometry", Snapshot: "2026-10-23"},
			{URL: mytishchiOfficialPermitsURL, Title: "Минжил МО: разрешение на ввод 18.08.2025, школа 1100 мест; с. 5, строка 146 (не дата постройки)", SourceID: "RU50-12-33815-2025/p5/row146", Match: "exact_address_geometry", Snapshot: "2025-08-18"},
		},
	},
	"msk-osm-relation-19989687": {
		address: "Мытищи, Улица мира, 1Б", rawName: "", geometrySHA256: "89cd2f1dc33acb6cf8f2b080a3e8021ebce44bbfb8093ee6c6c5794ed51f742d", sourceURL: "https://www.openstreetmap.org/relation/19989687",
		field: "years", precision: "source_building_year", sources: []Source{
			{URL: "https://mytyshi.ru/article/mytischinskaya-gorodskaya-prokuratura-informiruet-720210", Title: "Прокуратура: 27.08.2025 строительные работы гимназии №17, корпус 2, ещё продолжались", SourceID: "mytishchi-720210", Match: "exact_address_geometry", Snapshot: "2025-08-27"},
			{URL: "https://mytyshi.ru/article/v-mytischah-obsudili-otkrytie-novogo-korpusa-gimnazii-no-17-728005", Title: "Муниципалитет: 10.12.2025 работы выполнены, оформление документов; новый корпус 2, ул. Мира; адрес 1Б — муниципальный справочник", SourceID: "mytishchi-728005", Match: "exact_address_geometry", Snapshot: "2025-12-10"},
			{URL: mytishchiOfficialMunicipalURL, Title: "Отчёт №3642, с. 11: гимназия №17, корпус 2, введена в 2025", SourceID: "3642-2026-10-23/p11/gymnasium17", Match: "exact_address_geometry", Snapshot: "2026-10-23"},
		},
	},
	"msk-osm-way-1381515672": {
		address: "Мытищи, проспект Астрахова, 16А", rawName: "Детский Сад", geometrySHA256: "b9e87de7a72d3ed32a24d9d21c91aab7e393e186e57105eb798ff4aec3c7c65e", sourceURL: "https://www.openstreetmap.org/way/1381515672",
		field: "year_candidate", precision: "source_year_candidate", sources: []Source{
			{URL: mytishchiOfficialPermitsURL, Title: "Год ввода в эксплуатацию, принят за оценку года постройки; Минжил МО, с. 2, строка 74: разрешение на ввод 22.05.2025; вероятная привязка, OSM commercial", SourceID: "RU50-12-32375-2025/p2/row74", Match: "mytishchi_official_probable_kindergarten", Snapshot: "2025-05-22"},
			{URL: mytishchiOfficialMunicipalURL, Title: "Год ввода в эксплуатацию, принят за оценку года постройки; отчёт №3642, с. 11: детсад «Аистёнок»; вероятная привязка, OSM commercial", SourceID: "3642-2026-10-23/p11/aistenok", Match: "mytishchi_official_probable_kindergarten", Snapshot: "2026-10-23"},
		},
	},
	"msk-osm-way-1553590458": {
		address: "Мытищи, улица Кадомцева, 1/1", rawName: "", geometrySHA256: "2c5760aefe5e3928fa107b8f13e28b4750067f565a8a1f42c90e828b65e4688d", sourceURL: "https://www.openstreetmap.org/way/1553590458",
		field: "years", precision: "approximate", sources: []Source{
			{URL: mytishchiOfficialMunicipalURL, Title: "Год ввода в эксплуатацию, принят за оценку года постройки; отчёт №3642, с. 12: фермерский рынок, Кадомцева, стр. 1/1; день не установлен", SourceID: "3642-2026-10-23/p12/market", Match: "exact_address_geometry", Snapshot: "2026-10-23"},
		},
	},
	"msk-osm-way-1553592098": {
		address: "Мытищи, улица Мира, 32/1Б", rawName: "Pro.Хинкали", geometrySHA256: "64623ce41b1a0d9127ed26b8c96af804851b3e5fab806e0a4880260e2d29f138", sourceURL: "https://www.openstreetmap.org/way/1553592098",
		field: "years", precision: "approximate", sources: []Source{
			{URL: mytishchiOfficialMunicipalURL, Title: "Год ввода в эксплуатацию, принят за оценку года постройки; отчёт №3642, с. 12: магазин и общепит, Мира, стр. 32/1Б; не дата открытия арендатора", SourceID: "3642-2026-10-23/p12/retail", Match: "exact_address_geometry", Snapshot: "2026-10-23"},
		},
	},
}

func (m *Map) mytishchiOfficialClaims(city, id string) map[string][]Fact {
	if _, ok := mytishchiOfficialPins[id]; !ok || city != "msk" || m == nil {
		return nil
	}
	base := m.metro[city]
	if base == nil || base.mytishchi == nil {
		return nil
	}
	f, _ := base.mytishchi.byIDLocal(id)
	return mytishchiOfficialFeatureClaims(city, base, f)
}

// The binding is the exact reviewed physical contour in the frozen pack,
// never merely a name/address/parcel or a nearby building. The source
// confidence stays source_reported even after independent review.
func mytishchiOfficialFeatureClaims(city string, base *diskCity, f *Feature) map[string][]Fact {
	if city != "msk" || f == nil || base == nil || base.mytishchi == nil {
		return nil
	}
	pin, ok := mytishchiOfficialPins[f.ID]
	ext := base.mytishchi
	if !ok || !ext.isMytishchi || ext.manifest.Snapshot != voloshinoySnapshot ||
		ext.manifest.FootprintsSHA256 != voloshinoyFootprintsSHA ||
		ext.manifest.Files["data-000.bin"].SHA256 != "d6889c60e76d470f88f0a7e469ac58baba8e6c87e0df2f8283398ff1d7e4f102" ||
		f.metroSnapshot != voloshinoySnapshot || f.Properties.DistrictID != MytishchiLocality ||
		f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != pin.sourceURL ||
		f.Properties.Address != pin.address || f.Properties.Name != pin.rawName ||
		f.Properties.Reported["years"].Value != "" ||
		f.Properties.SiteIdentity != nil || f.Properties.SiteScope != "" || len(f.Properties.SiteReported) != 0 ||
		freeGeometryDigest(f.Geometry) != pin.geometrySHA256 {
		return nil
	}
	no := false
	facts := make([]Fact, 0, len(pin.sources))
	for _, s := range pin.sources {
		facts = append(facts, Fact{Value: "2025", Confidence: "source_reported", Verified: &no,
			CheckedAt: "2027-01-02", Evidence: "mytishchi_official_review", Precision: pin.precision, Source: s})
	}
	return map[string][]Fact{pin.field: facts}
}

// Preserve durable primary facts and conflicts. The owner's commissioning
// assumption applies only to an otherwise unknown construction year; it never
// replaces or re-labels an established actual year. A differing estimate is
// separate expanded-only evidence, and a probable match is always a candidate.
func mergeMytishchiOfficialClaims(base map[string]houses.BuildingFact, extra map[string][]Fact) map[string]houses.BuildingFact {
	if dates := extra["years"]; len(dates) != 0 && dates[0].Precision == "approximate" {
		old := base["years"]
		if old.Value != "" || old.Conflict {
			if !old.Conflict && old.Value == dates[0].Value {
				return base
			}
			candidates := append([]Fact(nil), dates...)
			for i := range candidates {
				candidates[i].Precision = "source_year_candidate"
			}
			return mergeVoloshinoyYearClaims(base, map[string][]Fact{"year_candidate": candidates})
		}
	}
	base = mergeMytishchiSupplementalClaims(base, extra)
	return mergeVoloshinoyYearClaims(base, map[string][]Fact{"year_candidate": extra["year_candidate"]})
}
