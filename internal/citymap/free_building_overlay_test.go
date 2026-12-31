package citymap

import (
	"archive/tar"
	"compress/gzip"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func copyFreeParts(t *testing.T, pattern string, dest io.Writer) {
	t.Helper()
	paths, err := filepath.Glob(pattern)
	if err != nil || len(paths) == 0 {
		t.Fatalf("missing committed snapshot parts: %s", pattern)
	}
	for _, path := range paths {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		_, copyErr := io.Copy(dest, f)
		f.Close()
		if copyErr != nil {
			t.Fatal(copyErr)
		}
	}
}

func assembleFreeSnapshots(t *testing.T) string {
	t.Helper()
	root := filepath.Join("..", "..", "map-data")
	dir := t.TempDir()
	spb, err := os.Create(filepath.Join(dir, "spb.geojson.gz"))
	if err != nil {
		t.Fatal(err)
	}
	copyFreeParts(t, filepath.Join(root, "spb.geojson.gz.part*"), spb)
	if err := spb.Close(); err != nil {
		t.Fatal(err)
	}
	for _, city := range []string{"msk", "bangkok"} {
		archivePath := filepath.Join(dir, city+".tar.gz")
		archive, err := os.Create(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		copyFreeParts(t, filepath.Join(root, city+".pack.tar.gz.part*"), archive)
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		archive, err = os.Open(archivePath)
		if err != nil {
			t.Fatal(err)
		}
		z, err := gzip.NewReader(archive)
		if err != nil {
			t.Fatal(err)
		}
		r := tar.NewReader(z)
		prefix := city + ".pack"
		if err := os.Mkdir(filepath.Join(dir, prefix), 0700); err != nil {
			t.Fatal(err)
		}
		for {
			h, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil {
				t.Fatal(err)
			}
			if h.Typeflag == tar.TypeDir && strings.TrimSuffix(h.Name, "/") == prefix {
				continue
			}
			if h.Typeflag != tar.TypeReg || filepath.Dir(h.Name) != prefix || h.Size > 200<<20 {
				t.Fatalf("unexpected tar member %q", h.Name)
			}
			f, err := os.Create(filepath.Join(dir, prefix, filepath.Base(h.Name)))
			if err != nil {
				t.Fatal(err)
			}
			_, copyErr := io.Copy(f, r)
			f.Close()
			if copyErr != nil {
				t.Fatal(copyErr)
			}
		}
		z.Close()
		archive.Close()
		os.Remove(archivePath)
	}
	return dir
}

func TestFreeBuildingOverlayActualPinnedSources(t *testing.T) {
	if !freeBuildingOverlayOK || len(freeBuildingOverlay.Records) != 10 {
		t.Fatal("embedded reviewed overlay invalid")
	}
	dir := assembleFreeSnapshots(t)
	index, err := houses.Load()
	if err != nil {
		t.Fatal(err)
	}
	m, err := Load(dir, index, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		city, id, field, datasetValue, license string
		conflict                               bool
		fields                                 int
	}{
		{"spb", "3e7bb3794d43ee29", "style", "архитектура неоклассицизма", "CC0-1.0", true, 2},
		{"bangkok", "bangkok-osm-way-32005418", "style", "неороманский стиль", "CC0-1.0", true, 3},
		{"msk", "msk-osm-way-30858316", "years", "1966", "ODbL-1.0", false, 1},
		{"msk", "msk-osm-way-128945764", "years", "конец XVII в.", "ODbL-1.0", true, 1},
	} {
		t.Run(tc.city+"/"+tc.id, func(t *testing.T) {
			facts := m.FreeBuildingClaims(tc.city, tc.id)
			if len(facts) != tc.fields || len(facts[tc.field]) != 2 {
				t.Fatalf("missing exact overlay facts/context: %v, spb digest=%s", facts, m.indexes["spb"].freeTransportSHA256)
			}
			f := facts[tc.field][0]
			if f.Value != tc.datasetValue || f.Source.License != tc.license {
				t.Fatalf("incorrect dataset fact %v", f)
			}
			for _, values := range facts {
				for _, v := range values {
					if v.Confidence != "source_reported" || v.IsVerified() || v.Verified == nil || v.Source.SourceID == "" || v.Source.Snapshot != "2026-12-31" {
						t.Fatalf("incorrect source provenance: %+v", v)
					}
				}
			}
			context := facts[tc.field][1]
			if context.Source.License != "" || context.Source.LicenseURL != "" || context.Evidence != "reviewed_public_facts" {
				t.Fatalf("misrepresented public citation licence: %+v", context)
			}
			canonical := houses.BuildBuildingFacts(facts)
			field := canonical[tc.field]
			if len(field.Sources) != 2 || field.Conflict != tc.conflict {
				t.Fatalf("disagreement/corroboration lost: %+v", field)
			}
			if tc.conflict && (field.Value != "" || field.Confidence != "conflict") || !tc.conflict && field.Value != tc.datasetValue {
				t.Fatalf("silently selected a disputed label: %+v", field)
			}
			if tc.city == "spb" {
				h, ok := index.ByID(tc.id)
				if !ok || h.Style != nil || h.Purpose != nil {
					t.Fatal("legacy immutable field mutated")
				}
				if canonical["purpose"].Value != "Музей Фаберже" {
					t.Fatal("actual building use missing")
				}
			} else {
				raw, ok := m.Feature(tc.city, tc.id)
				if !ok || raw.Properties.Reported[tc.field].Value != "" {
					t.Fatal("immutable pack mutated")
				}
			}
			if tc.city == "bangkok" && (canonical["years"].Value != "1909–1918" || canonical["purpose"].Value != "Католический кафедральный собор" || canonical["architect"].Value != "") {
				t.Fatalf("predecessor/opening year or unnamed architect leaked: %+v", canonical)
			}
			facts[tc.field][0].Value = "unexpected"
			*facts[tc.field][0].Verified = true
			if again := m.FreeBuildingClaims(tc.city, tc.id)[tc.field][0]; again.Value != tc.datasetValue || again.IsVerified() {
				t.Fatal("overlay facts shared mutable state")
			}
		})
	}
	for _, tc := range []struct{ city, id string }{
		{"samui", "samui-osm-way-179791388"}, {"bangkok", "bangkok-osm-way-342271323"},
		{"msk", "msk-osm-way-32005418"}, {"spb", "spb-osm-relation-1484228"},
		{"bangkok", "bangkok-osm-way-245676490"}, {"nyc", "123"},
	} {
		if facts := m.FreeBuildingClaims(tc.city, tc.id); len(facts) != 0 {
			t.Fatalf("wrong place/known/unsupported city inherited free claims: %v", tc)
		}
	}
	// Integration: the actual building card and unified GET get the same
	// free source fields (including unresolved source disagreements).
	// No paid provider or unified journal is installed for this check.
	m.SetUnifiedFreeClaims(m.FreeBuildingClaims)
	// Batch 2 uses two independent review paths: exact public identifiers
	// plus a building-specific source corroborating the structured claim.
	// The immutable pack stays unchanged and ordinary/unified reads agree.
	expected := make(map[string]map[string]string)
	expected["msk-osm-way-46932330"] = map[string]string{"architect": "Фёдор Осипович Шехтель", "style": "архитектура модерна"}
	expected["msk-osm-way-48585251"] = map[string]string{"architect": "Калмыков, Александр Михайлович"}
	expected["msk-osm-way-163742857"] = map[string]string{"architect": "Сергей Михайлович Гончаров"}
	expected["msk-osm-way-52132579"] = map[string]string{"architect": "Ричард Нилл Фримен", "style": "неоготика"}
	expected["msk-osm-way-48859890"] = map[string]string{"style": "русское узорочье"}
	expected["msk-osm-way-45848497"] = map[string]string{"style": "конструктивистская архитектура"}
	for id, fields := range expected {
		t.Run("batch2/"+id, func(t *testing.T) {
			facts := m.FreeBuildingClaims("msk", id)
			if len(facts) != len(fields) {
				t.Fatalf("unexpected new facts: %+v", facts)
			}
			raw, ok := m.Feature("msk", id)
			if !ok {
				t.Fatal("exact underlying map footprint missing")
			}
			d, ok := m.UnifiedRead("msk", id, "", false, index, nil)
			if !ok || d.SearchAvailable {
				t.Fatalf("read-only unified projection unavailable: %+v", d)
			}
			ordinary, ok := m.Detail("msk", id)
			if !ok {
				t.Fatal("ordinary detail missing")
			}
			for field, want := range fields {
				values := facts[field]
				if len(values) != 1 || values[0].Value != want || values[0].IsVerified() ||
					values[0].Confidence != "source_reported" || values[0].Source.License != "CC0-1.0" ||
					values[0].Source.SourceID == "" || raw.Properties.Reported[field].Value != "" {
					t.Fatalf("missing, ambiguous or misattributed new field %s: %+v", field, values)
				}
				unified := d.BuildingFacts[field]
				projected := ordinary.BuildingFacts[field]
				if unified.Value != want || unified.Conflict || projected.Value != want ||
					projected.Conflict || len(unified.Sources) != 1 || len(projected.Sources) != 1 ||
					fieldIn(d.MissingFields, field) {
					t.Fatalf("unified/ordinary projection mismatch %s: %+v, %+v", field, unified, projected)
				}
			}
			if len(m.FreeBuildingClaims("bangkok", id)) != 0 {
				t.Fatal("Moscow claim leaked across cities")
			}
		})
	}
	for _, tc := range []struct {
		city, id, field, value string
		conflict               bool
	}{
		{"spb", "3e7bb3794d43ee29", "style", "", true},
		{"spb", "3e7bb3794d43ee29", "purpose", "Музей Фаберже", false},
		{"msk", "msk-osm-way-30858316", "years", "1966", false},
		{"msk", "msk-osm-way-128945764", "years", "", true},
		{"bangkok", "bangkok-osm-way-32005418", "style", "", true},
		{"bangkok", "bangkok-osm-way-32005418", "years", "1909–1918", false},
	} {
		t.Run("integration/"+tc.city+"/"+tc.id+"/"+tc.field, func(t *testing.T) {
			d, ok := m.UnifiedRead(tc.city, tc.id, "", false, index, nil)
			if !ok || d.SearchAvailable {
				t.Fatalf("read-only unified projection unavailable: %+v", d)
			}
			f := d.BuildingFacts[tc.field]
			if f.Value != tc.value || f.Conflict != tc.conflict || fieldIn(d.MissingFields, tc.field) {
				t.Fatalf("unified free fact mismatch: %+v", f)
			}
			var ordinary map[string]houses.BuildingFact
			if tc.city == "spb" {
				h, ok := index.ByID(tc.id)
				if !ok {
					t.Fatal("legacy building missing")
				}
				ordinary = m.ProjectUnifiedLegacy(h).BuildingFacts
			} else {
				h, ok := m.Detail(tc.city, tc.id)
				if !ok {
					t.Fatal("map building missing")
				}
				ordinary = h.BuildingFacts
			}
			projected := ordinary[tc.field]
			if projected.Value != f.Value || projected.Conflict != f.Conflict || len(projected.Sources) != len(f.Sources) {
				t.Fatalf("ordinary and unified free facts diverged: ordinary=%+v unified=%+v", projected, f)
			}
		})
	}
	// Simulate the future map snapshot and explicit raw source version drift.
	idx := m.indexes["spb"]
	originalSHA := idx.freeTransportSHA256
	idx.freeTransportSHA256 = strings.Repeat("0", 64)
	if m.FreeBuildingClaims("spb", "3e7bb3794d43ee29") != nil {
		t.Fatal("changed SPb compressed snapshot accepted")
	}
	idx.freeTransportSHA256 = originalSHA
	b := idx.freeBindings["spb-osm-relation-1484228"]
	idx.freeBindings["spb-osm-relation-1484228"] = freeSourceBinding{ID: b.ID, Version: b.Version + 1, QID: b.QID}
	if m.FreeBuildingClaims("spb", "3e7bb3794d43ee29") != nil {
		t.Fatal("changed raw OSM version accepted")
	}
	idx.freeBindings["spb-osm-relation-1484228"] = b
	disk := m.metro["bangkok"]
	snapshot := disk.manifest.Snapshot
	disk.manifest.Snapshot = "2027-01-01"
	if m.FreeBuildingClaims("bangkok", "bangkok-osm-way-32005418") != nil {
		t.Fatal("changed metro snapshot accepted")
	}
	disk.manifest.Snapshot = snapshot
}

func TestFreeOverlayManifestRejectsInvalidIdentityAndProvenance(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*freeBuildingData)
	}{
		{"scope site", func(d *freeBuildingData) { d.Records[0].Scope = "site" }},
		{"wrong city", func(d *freeBuildingData) { d.Records[0].City = "msk" }},
		{"duplicate identity", func(d *freeBuildingData) { d.Records = append(d.Records, d.Records[0]) }},
		{"source ID missing", func(d *freeBuildingData) { d.Records[0].SourceID = "" }},
		{"other source", func(d *freeBuildingData) { d.Records[0].Claims[0].Source.URL = "https://example.com/object" }},
		{"unknown license", func(d *freeBuildingData) { d.Records[0].Claims[0].Source.License = "" }},
		{"coarse coordinate", func(d *freeBuildingData) { d.Records[0].WikidataPoint.Precision = .01 }},
		{"Wikidata inception as year", func(d *freeBuildingData) {
			d.Records[0].Claims[0].Field = "years"
			d.Records[0].Claims[0].Source.SourceID = "Q2495658/rev-1/P571/fake"
		}},
		{"bad digest", func(d *freeBuildingData) { d.Records[0].GeometrySHA256 = "bad" }},
		{"unlicensed context outside exact allowlist", func(d *freeBuildingData) { d.Records[0].Claims[1].Source.URL = "https://evil.example/style" }},
		{"context claim fabricated value", func(d *freeBuildingData) {
			d.Records[0].Claims[1].Value = "fake"
			d.Records[0].Claims[1].RawValue = "fake"
		}},
		{"context without licensed anchor", func(d *freeBuildingData) { d.Records[0].Claims = d.Records[0].Claims[1:] }},
		{"duplicate same fact source", func(d *freeBuildingData) { d.Records[0].Claims[1] = d.Records[0].Claims[0] }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data freeBuildingData
			if err := json.Unmarshal(freeBuildingBytes, &data); err != nil {
				t.Fatal(err)
			}
			tc.edit(&data)
			raw, _ := json.Marshal(data)
			if _, ok := loadFreeBuildingOverlay(raw); ok {
				t.Fatal("invalid manifest accepted")
			}
		})
	}
}

func TestFreeOverlayFeatureBindingChecksShapeAndSite(t *testing.T) {
	r := freeBuildingOverlay.Records[0]
	g := Geometry{Type: "Polygon", Coordinates: json.RawMessage(`[[[100.5150,13.7230],[100.5154,13.7230],[100.5154,13.7232],[100.5150,13.7232],[100.5150,13.7230]]]`)}
	r.GeometrySHA256 = freeGeometryDigest(g)
	f := Feature{Type: "Feature", ID: r.FeatureID, Geometry: g, Properties: Properties{Source: "OpenStreetMap", SourceURL: r.SourceURL, Name: r.OSMName, Address: r.OSMAddress}}
	if err := f.prepare(); err != nil {
		t.Fatal(err)
	}
	if !r.matchFeature(&f, g) {
		t.Fatal("valid fixture rejected")
	}
	for _, edit := range []func(*Feature){
		func(f *Feature) { f.ID = "bangkok-osm-way-2" },
		func(f *Feature) { f.Properties.Name = "adjacent building" },
		func(f *Feature) { f.Properties.SourceURL = "https://www.openstreetmap.org/way/100" },
		func(f *Feature) { f.Properties.SiteScope = "site" },
	} {
		next := f
		edit(&next)
		if r.matchFeature(&next, g) {
			t.Fatal("wrong identity passed")
		}
	}
	g2 := Geometry{Type: "Polygon", Coordinates: json.RawMessage(`[[[100.515,13.723],[100.5154,13.723],[100.5154,13.7232],[100.515,13.7232],[100.515,13.723]]]`)}
	if r.matchFeature(&f, g2) && !reflect.DeepEqual(g, g2) {
		t.Fatal("changed source geometry digest passed")
	}
}
