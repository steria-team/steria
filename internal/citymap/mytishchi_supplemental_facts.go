package citymap

import "github.com/steria-team/steria/internal/houses"

// Exactly four owner-approved date/period claims and three separate source
// address observations. The dated heritage images corroborate the mapped
// physical identity; the dates come from the registry/decrees, not the photo.
// The court has no approved construction year.
// Evidence SHA-256: 3dc87086eceecfce61830262398a067c38d771f10709374cc8344b61736a18b3.
type mytishchiSupplementalPin struct {
	year, precision, address string
	source                   Source
}

var mytishchiSupplementalPins = map[string]mytishchiSupplementalPin{
	"msk-osm-way-143812937": {
		year: "конец XIX – начало XX вв.", precision: "source_construction_period_current_building",
		source: Source{URL: "https://mosreg.ru/download/document/1361144",
			Title:    "ГУКН Московской области, 06РВ-431: название — конец XIX – начало XX вв.; приложение 1 — конец XIX в.; план с. 7, фото с. 15–16",
			SourceID: "06РВ-431/2026-06-03/pp.4,7,8,11,15,16", Snapshot: "2026-06-03"},
	},
	"msk-osm-way-995878022": {
		year: "1910-е годы", precision: "source_construction_period_current_building",
		source: Source{URL: "https://mosreg.ru/download/document/1361771",
			Title:    "ГУКН Московской области, 06РВ-457: дача Репневых, 1910-е; план с. 7, фото с. 15–16",
			SourceID: "06РВ-457/2026-06-10/pp.4,7,8,11,15,16", Snapshot: "2026-06-10"},
	},
	"msk-osm-way-1555328948": {
		year: "1949", precision: "source_building_year", address: "Мытищи, 1-й проезд Матросова, 3",
		source: Source{URL: "https://tochno.st/datasets/gisgkh",
			Title:    "Минстрой, ГИС ЖКХ; обработка «Если быть точным»; точка реестра внутри контура, дом подтверждён фотографией",
			SourceID: "082f14eb-ebab-40cc-a581-5ac7085c8344", Snapshot: "2026-08",
			License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/"},
	},
	"msk-osm-way-395004956": {
		year: "1896–1898", precision: "construction_year_range", address: "Мытищи, улица Колонцова, строение 4/95",
		source: Source{URL: "https://mosreg.ru/download/document/1133269",
			Title:    "ГУКН Московской области, 34РВ-163: водонапорная башня; период 1896–1898; план с. 4",
			SourceID: "34РВ-163/2021/pp.1,3,4", Snapshot: "2021"},
	},
	"msk-osm-way-127293015": {
		address: "Мытищи, улица Колонцова, 15",
		source: Source{URL: "https://mitishy--mo.sudrf.ru/modules.php?name=info_court&rid=1",
			Title:    "Мытищинский городской суд: почтовый адрес; физический контур подтверждён фото и точкой OSM 5144632570",
			SourceID: "court-postal-address", Snapshot: "2027-01-02"},
	},
}

func (m *Map) mytishchiSupplementalClaims(city, id string) map[string][]Fact {
	if _, ok := mytishchiSupplementalPins[id]; !ok || city != "msk" || m == nil {
		return nil
	}
	base := m.metro[city]
	if base == nil || base.mytishchi == nil {
		return nil
	}
	f, found := base.mytishchi.byIDLocal(id)
	if !found {
		return nil
	}
	return mytishchiSupplementalFeatureClaims(city, base, f)
}

// Shared exact gate also used on already-read viewport contours: no extra
// pack lookup on the map path, and no work for unrelated feature IDs.
func mytishchiSupplementalFeatureClaims(city string, base *diskCity, f *Feature) map[string][]Fact {
	if city != "msk" || base == nil || base.mytishchi == nil || f == nil {
		return nil
	}
	pin, ok := mytishchiSupplementalPins[f.ID]
	if !ok {
		return nil
	}
	ext := base.mytishchi
	if !ext.isMytishchi || ext.manifest.Snapshot != mytishchiPhotoSnapshot ||
		ext.manifest.FootprintsSHA256 != mytishchiPhotoFootprints ||
		ext.manifest.Files["data-000.bin"].SHA256 != "d6889c60e76d470f88f0a7e469ac58baba8e6c87e0df2f8283398ff1d7e4f102" ||
		f.metroSnapshot != mytishchiPhotoSnapshot {
		return nil
	}
	p, pinned := findMytishchiPhotoPin(f.ID)
	if !pinned || !p.matchesFeature(f) || len(f.Properties.SiteReported) != 0 {
		return nil
	}
	claims := map[string][]Fact{}
	no := false
	fact := func(value, precision string) Fact {
		src := pin.source
		src.Match = "reviewed_exact_subject"
		return Fact{Value: value, Confidence: "source_reported", Verified: &no,
			Evidence: "mytishchi_supplemental_review", Precision: precision,
			CheckedAt: "2027-01-02", Source: src}
	}
	if pin.year != "" {
		claims["years"] = []Fact{fact(pin.year, pin.precision)}
	}
	if pin.address != "" {
		claims["address_candidate"] = []Fact{fact(pin.address, "source_building_address_candidate")}
	}
	return claims
}

// Never overwrite durable/previously collected fields, including conflicts.
// An existing differing year retains its original main value and the new
// period remains a separate contextual candidate. The address never becomes
// the raw or canonical address and never affects identity or search.
func mergeMytishchiSupplementalClaims(base map[string]houses.BuildingFact, extra map[string][]Fact) map[string]houses.BuildingFact {
	if len(extra) == 0 {
		return base
	}
	if base == nil {
		base = map[string]houses.BuildingFact{}
	}
	if dates := extra["years"]; len(dates) != 0 {
		primary := base["years"]
		if primary.Conflict || primary.Value != "" && primary.Value != dates[0].Value {
			existing := base["year_candidate"]
			claims := append(append([]Fact(nil), existing.Sources...), dates...)
			// Preserve an existing candidate/conflict, including a scalar left
			// by older implementations without canonical sources.
			if (existing.Value == "" && !existing.Conflict) || len(existing.Sources) > 0 {
				base["year_candidate"] = houses.BuildBuildingFacts(map[string][]Fact{"year_candidate": claims})["year_candidate"]
			}
		} else {
			base = mergeVoloshinoyYearClaims(base, map[string][]Fact{"years": dates})
		}
	}
	if addresses := extra["address_candidate"]; len(addresses) != 0 {
		existing := base["address_candidate"]
		if existing.Value == "" && !existing.Conflict {
			base["address_candidate"] = houses.BuildBuildingFacts(map[string][]Fact{"address_candidate": addresses})["address_candidate"]
		}
	}
	return base
}
