package citymap

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestBangkokRegistryActualPack(t *testing.T) {
	dir := t.TempDir()
	assembleFreeMetroPacks(t, filepath.Join("..", "..", "map-data"), dir, "bangkok")
	pack, err := openDiskCity(dir, "bangkok")
	if err != nil {
		t.Fatal(err)
	}
	defer pack.close()
	m := &Map{metro: map[string]*diskCity{"bangkok": pack}}
	if len(bangkokRegistry.byID) != 21 {
		t.Fatalf("invalid overlay: %d", len(bangkokRegistry.byID))
	}
	for id, r := range bangkokRegistry.byID {
		f, ok := pack.byID(id)
		if !ok {
			t.Fatal(id)
		}
		rows := bangkokRegistry.claims("bangkok", pack, f)
		if len(rows) != len(r.Claims) {
			t.Fatalf("%s accepted %d/%d", id, len(rows), len(r.Claims))
		}
		card, ok := m.Detail("bangkok", id)
		if !ok {
			t.Fatal(id)
		}
		search, ok := m.UnifiedRead("bangkok", id, "", false, nil, nil)
		if !ok {
			t.Fatal(id)
		}
		expanded := ProjectUnifiedAccuracy(search, "expanded")
		strict := ProjectUnifiedAccuracy(search, "strict")
		balanced := ProjectUnifiedAccuracy(search, "balanced")
		for _, claim := range r.Claims {
			for _, got := range []string{card.BuildingFacts[claim.Field].Value, expanded.BuildingFacts[claim.Field].Value} {
				if got != claim.Value {
					t.Fatalf("%s %s: %q != %q", id, claim.Field, got, claim.Value)
				}
			}
			got := expanded.BuildingFacts[claim.Field]
			if got.Confidence != "source_reported" || len(got.Sources) != 1 || got.Sources[0].IsVerified() ||
				got.Sources[0].Source.Match != "thai_register_"+r.Match || got.Sources[0].Source.SourceID != r.SourceID {
				t.Fatalf("%s invalid provenance: %+v", id, got)
			}
			if r.SourceKind == "fad" && got.Sources[0].Source.Title != "Fine Arts Department / BKKx · "+r.SourceID {
				t.Fatalf("%s FAD record identifier missing from visible source title", id)
			}
			if got.Sources[0].Source.URL != r.SourceURL {
				t.Fatalf("%s original source URL missing", id)
			}
			if strings.HasPrefix(r.Match, "probable") {
				if balanced.BuildingFacts[claim.Field].Value != "" || len(balanced.BuildingFacts[claim.Field].Sources) != 0 || !fieldIn(balanced.FilteredFields, claim.Field) {
					t.Fatalf("%s probable registry claim leaked into balanced", id)
				}
			} else if balanced.BuildingFacts[claim.Field].Value != claim.Value || fieldIn(balanced.FilteredFields, claim.Field) {
				t.Fatalf("%s non-probable source report lost from balanced", id)
			}
			if strict.BuildingFacts[claim.Field].Value != "" || !fieldIn(strict.FilteredFields, claim.Field) {
				t.Fatalf("%s %s leaked into strict", id, claim.Field)
			}
		}
		if r.SourceKind == "dol" || strings.HasPrefix(r.Match, "probable") {
			if card.BuildingFacts["years"].Value != "" || !fieldIn(search.MissingFields, "years") {
				t.Fatalf("%s registered/possible association became year", id)
			}
		}
		if card.Name != f.Properties.Name || card.Address != f.Properties.Address {
			t.Fatalf("%s changed identity", id)
		}
	}
	// The independently reviewed existing cathedral year remains untouched.
	card, ok := m.Detail("bangkok", "bangkok-osm-way-32005418")
	if !ok || card.BuildingFacts["heritage_status"].Value == "" {
		t.Fatal("cathedral registry record missing")
	}
	m.SetUnifiedFreeClaims(m.OpenBuildingClaims)
	card, ok = m.Detail("bangkok", "bangkok-osm-way-32005418")
	if !ok || card.BuildingFacts["years"].Value != "1909–1918" || card.BuildingFacts["heritage_status"].Value == "" {
		t.Fatalf("prior cathedral facts lost: %+v", card.BuildingFacts)
	}
	if m.bangkokRegisterClaims("msk", "bangkok-osm-way-32005418") != nil ||
		m.bangkokRegisterClaims("bangkok", "bangkok-osm-way-1") != nil ||
		(&Map{}).bangkokRegisterClaims("bangkok", "bangkok-osm-way-32005418") != nil ||
		(*Map)(nil).bangkokRegisterClaims("bangkok", "bangkok-osm-way-32005418") != nil {
		t.Fatal("invalid map matched")
	}
	f, _ := pack.byID("bangkok-osm-way-107936513")
	if !m.viewportReviewed("bangkok", f) {
		t.Fatal("architectural fields not marked on viewport")
	}
	for _, edit := range []func(*Feature){
		func(f *Feature) { f.ID = "bangkok-osm-way-1" },
		func(f *Feature) { f.Properties.Name = "other" },
		func(f *Feature) { f.Properties.Address = "other" },
		func(f *Feature) { f.Properties.Source = "other" },
		func(f *Feature) { f.Properties.SourceURL = "https://example.org/" },
		func(f *Feature) { f.Geometry.Coordinates = []byte(`[[[100,13],[101,13],[101,14],[100,13]]]`) },
		func(f *Feature) { f.Properties.SiteScope = "site" },
		func(f *Feature) { f.Properties.SiteIdentity = &OSMIdentity{} },
		func(f *Feature) { f.Properties.SiteReported = map[string]Fact{"name": {Value: "site"}} },
	} {
		stale := *f
		edit(&stale)
		if bangkokRegistry.claims("bangkok", pack, &stale) != nil {
			t.Fatal("stale shape accepted")
		}
	}
	for _, v := range []string{"snapshot", "sha", "city"} {
		copyPack := &diskCity{manifest: pack.manifest}
		switch v {
		case "snapshot":
			copyPack.manifest.Snapshot = "new"
		case "sha":
			copyPack.manifest.FootprintsSHA256 = "new"
		case "city":
			copyPack.manifest.City = "msk"
		}
		if bangkokRegistry.claims("bangkok", copyPack, f) != nil {
			t.Fatal("stale pack accepted")
		}
	}
	if bangkokRegistry.claims("bangkok", pack, nil) != nil || bangkokRegistry.claims("bangkok", nil, f) != nil ||
		bangkokRegistry.claims("msk", pack, f) != nil {
		t.Fatal("bad argument accepted")
	}
}

func TestBangkokRegistryDamaged(t *testing.T) {
	for _, mutate := range []func(*bangkokRegistryData){
		func(d *bangkokRegistryData) { d.Version = 2 },
		func(d *bangkokRegistryData) { d.CheckedAt = "" },
		func(d *bangkokRegistryData) { d.FADSnapshot = "" },
		func(d *bangkokRegistryData) { d.FADSHA256 = "bad" },
		func(d *bangkokRegistryData) { d.MapSnapshot = "" },
		func(d *bangkokRegistryData) { d.FootprintsSHA256 = "bad" },
		func(d *bangkokRegistryData) { d.Records = nil },
		func(d *bangkokRegistryData) { d.Records[0].FeatureID = "msk-osm-way-1" },
		func(d *bangkokRegistryData) { d.Records[0].GeometrySHA256 = "a" },
		func(d *bangkokRegistryData) { d.Records[0].OSMVersion = 0 },
		func(d *bangkokRegistryData) { d.Records[0].DataName = "" },
		func(d *bangkokRegistryData) { d.Records[0].Claims = nil },
		func(d *bangkokRegistryData) { d.Records = append(d.Records, d.Records[0]) },
		func(d *bangkokRegistryData) {
			r := d.Records[0]
			r.SourceID = "fad-12345"
			d.Records = append(d.Records, r)
		},
		func(d *bangkokRegistryData) { d.Records[0].SourceID = "not-fad" },
		func(d *bangkokRegistryData) { d.Records[0].SourceURL = "https://example.org" },
		func(d *bangkokRegistryData) { d.Records[0].Match = "unknown" },
		func(d *bangkokRegistryData) { d.Records[0].SourceKind = "unknown" },
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if d.Records[i].Match == "osm_id" {
					d.Records[i].OSMName = ""
					return
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if strings.HasPrefix(d.Records[i].Match, "probable") {
					d.Records[i].Claims = append(d.Records[i].Claims, bangkokRegistryClaim{Field: "years", Value: "1888", Precision: "source_qualified_period"})
					return
				}
			}
		},
		func(d *bangkokRegistryData) { d.Records[0].Claims[0].Field = "address" },
		func(d *bangkokRegistryData) { d.Records[0].Claims[0].Value = "" },
		func(d *bangkokRegistryData) { d.Records[0].Claims[0].Precision = "unknown" },
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if d.Records[i].SourceKind == "dol" {
					d.Records[i].SourceID = "wrong"
					return
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if d.Records[i].SourceKind == "dol" {
					d.Records[i].SourceURL = "https://example.org"
					return
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if d.Records[i].SourceKind == "dol" {
					d.Records[i].Match = "osm_id"
					return
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if d.Records[i].SourceKind == "dol" {
					d.Records[i].Claims[0].Field = "years"
					return
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if d.Records[i].SourceKind == "dol" {
					d.Records[i].Claims[0].Precision = "source_text"
					return
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if len(d.Records[i].Claims) > 1 {
					d.Records[i].Claims = append(d.Records[i].Claims, d.Records[i].Claims[0])
					return
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				for j, c := range d.Records[i].Claims {
					if c.Field == "years" {
						d.Records[i].Claims[j].Precision = "exact"
						return
					}
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				for j, c := range d.Records[i].Claims {
					if c.Field == "style" {
						d.Records[i].Claims[j].Precision = "exact"
						return
					}
				}
			}
		},
		func(d *bangkokRegistryData) {
			for i := range d.Records {
				if d.Records[i].Match == "osm_id" {
					d.Records[i].Claims = []bangkokRegistryClaim{{Field: "style", Value: "x", Precision: "source_text"}}
					return
				}
			}
		},
	} {
		var d bangkokRegistryData
		if err := json.Unmarshal(bangkokRegistryBytes, &d); err != nil {
			t.Fatal(err)
		}
		mutate(&d)
		raw, _ := json.Marshal(d)
		if len(loadBangkokRegistry(raw).byID) > 0 {
			t.Fatal("damaged registry accepted")
		}
	}
	if len(loadBangkokRegistry([]byte("not JSON")).byID) > 0 {
		t.Fatal("invalid JSON")
	}
}
