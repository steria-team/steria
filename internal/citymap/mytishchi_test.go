package citymap

import (
	"fmt"
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"testing"
)

func makeLocalPack(t *testing.T, dir, address string, id int, x, y float64, snapshot string) {
	t.Helper()
	if e := os.MkdirAll(dir, 0755); e != nil {
		t.Fatal(e)
	}
	data := fmt.Sprintf(`{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-way-%d","geometry":{"type":"Polygon","coordinates":[[[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f]]]},"properties":{"name":"","address":%q,"source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/%d"}}]}`, id, x, y, x+.0001, y, x+.0001, y+.0001, x, y+.0001, x, y, address, id)
	input := filepath.Join(dir, "source.json")
	if e := os.WriteFile(input, []byte(data), 0644); e != nil {
		t.Fatal(e)
	}
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: snapshot, Mytishchi: filepath.Base(dir) == "mytishchi"}); e != nil {
		t.Fatal(e)
	}
}

func TestMytishchiExtendsMoscowWithoutChangingBase(t *testing.T) {
	dir := t.TempDir()
	const mskSnapshot = "2026-12-29T00:11:00Z"
	const mytSnapshot = "2027-01-01T00:04:00Z"
	makeLocalPack(t, dir, "улица Мира, 10", 1, 37.61, 55.75, mskSnapshot)
	baseManifest, _ := os.ReadFile(filepath.Join(dir, "msk.pack", "manifest.json"))
	makeLocalPack(t, filepath.Join(dir, "mytishchi"), "Мытищи, улица Мира, 10", 2, 37.73, 55.91, mytSnapshot)
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	baseAfter, _ := os.ReadFile(filepath.Join(dir, "msk.pack", "manifest.json"))
	if string(baseAfter) != string(baseManifest) || m.metro["msk"].manifest.Count != 1 {
		t.Fatal("Moscow pack changed")
	}
	if m.CityAvailable("mytishchi") {
		t.Fatal("unexpected sixth city")
	}
	if m.metro["msk"].mytishchi == nil {
		t.Fatal("extension not loaded")
	}
	for _, c := range m.Cities() {
		if c.ID == "msk" && c.BuildingCount != 2 {
			t.Fatal(c)
		}
	}
	card, ok := m.Lookup("msk", "улица Мира, 10")
	if !ok || card.ID != "msk-osm-way-1" || card.Sources[0].Snapshot != mskSnapshot {
		t.Fatal(card, ok)
	}
	card, ok = m.Lookup("msk", "Мытищи, улица Мира, 10")
	if !ok || card.ID != "msk-osm-way-2" || card.Sources[0].Snapshot != mytSnapshot {
		t.Fatal(card, ok)
	}
	h := card.House.(houses.House)
	if h.CityID != "msk" || h.DistrictID != "mytishchi" || !h.CanGenerateIllustration() {
		t.Fatal(h)
	}
	if _, reason := m.photoIdentity(card); reason != "unsupported_locality" {
		t.Fatal(reason)
	}
	// The search for facts is open; the town goes apart from the address.
	target, ok := m.unifiedTarget("msk", card.ID, nil, nil)
	if !ok || target.reason != "" || target.req.City != "msk" || target.req.Locality != MytishchiLocality || target.req.Address != "улица Мира, 10" {
		t.Fatalf("%+v", target)
	}
	if !target.req.UnifiedAddressKnown("улица Мира, 10") || target.req.UnifiedAddressKnown("улица Мира, 11") {
		t.Fatal("address lookup")
	}
	if target, ok = m.unifiedTarget("msk", "msk-osm-way-1", nil, nil); !ok || target.reason != "" || target.req.Locality != "" {
		t.Fatalf("%+v", target)
	}
	if a, status := m.AutomaticApproximateCandidate("msk", card.ID); status != "photo_lookup_not_supported" || !a.AutoApproximateEligible {
		t.Fatal(status)
	}
	if s := m.Suggest("msk", "Мытищи"); len(s) != 1 || s[0].FeatureID != card.ID {
		t.Fatal(s)
	}
	if s := m.Suggest("msk", "улица Мира"); len(s) != 1 || s[0].FeatureID != "msk-osm-way-1" {
		t.Fatal(s)
	}
	if r := m.Features("msk", Bounds{37.729, 55.909, 37.732, 55.912}, 17); len(r.Features) != 1 || r.Features[0].ID != card.ID {
		t.Fatal(r)
	}
	if r := m.Features("msk", Bounds{37.609, 55.749, 37.612, 55.752}, 17); len(r.Features) != 1 || r.Features[0].ID != "msk-osm-way-1" {
		t.Fatal(r)
	}
	if r := m.Features("msk", Bounds{37.729, 55.909, 37.732, 55.912}, 14); len(r.Features) != 0 {
		t.Fatal(r)
	}
}

func TestMytishchiDuplicateIDFailsClosed(t *testing.T) {
	dir := t.TempDir()
	makeLocalPack(t, dir, "улица Мира, 10", 1, 37.61, 55.75, "2026-12-29T00:11:00Z")
	makeLocalPack(t, filepath.Join(dir, "mytishchi"), "Мытищи, улица Мира, 10", 1, 37.73, 55.91, "2027-01-01T00:04:00Z")
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e == nil || m.metro["msk"].mytishchi != nil {
		t.Fatal("accepted collision", e)
	}
	if _, ok := m.Lookup("msk", "улица Мира, 10"); !ok {
		t.Fatal("base must remain usable")
	}
}

func TestMytishchiOSMYearAndFloorsSourceReported(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "source.json")
	data := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-way-100","geometry":{"type":"Polygon","coordinates":[[[37.73,55.91],[37.731,55.91],[37.731,55.911],[37.73,55.911],[37.73,55.91]]]},"properties":{"address":"Мытищи, улица Мира, 10","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/100","tags":{"building":"apartments","start_date":"1988","building:levels":"9","phone":"ignore"}}}]}`
	if e := os.WriteFile(input, []byte(data), 0644); e != nil {
		t.Fatal(e)
	}
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: "2027-01-01T00:04:00Z", Mytishchi: true}); e != nil {
		t.Fatal(e)
	}
	d, e := openDiskCity(dir, "msk", mytishchiCoverage)
	if e != nil {
		t.Fatal(e)
	}
	defer d.close()
	f, ok := d.byID("msk-osm-way-100")
	if !ok || d.manifest.KnownCount != 1 || f.Properties.OSMTags != nil {
		t.Fatal(f, ok, d.manifest)
	}
	for field, value := range map[string]string{"years": "1988", "floors": "9"} {
		fact := f.Properties.Reported[field]
		if fact.Value != value || fact.Confidence != "source_reported" || fact.IsVerified() || fact.Source.URL != "https://www.openstreetmap.org/way/100" || fact.Source.License != "ODbL-1.0" {
			t.Fatal(fact)
		}
	}
	for _, tag := range []string{"1917", "2028", "1988-1991", "~1990", "2000-01-01"} {
		f := Feature{Properties: Properties{OSMTags: map[string]string{"building": "apartments", "start_date": tag, "building:levels": "9;12"}}}
		attachMytishchiOSMTags(&f, "2027-01-01T00:04:00Z")
		if len(f.Properties.Reported) > 0 {
			t.Fatal(tag, f)
		}
	}
}

func checkMytishchiRealPack(t *testing.T, m *Map, index *houses.Index) {
	t.Helper()
	base := m.metro["msk"]
	if base.manifest.Count != 290204 || base.manifest.FootprintsSHA256 != "731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade" {
		t.Fatal("original Moscow footprint set changed")
	}
	ext := base.mytishchi
	if ext == nil || ext.manifest.Count != 7167 || ext.manifest.KnownCount != 1584 || ext.manifest.Snapshot != "2027-01-01T00:04:00Z" {
		t.Fatal("real Mytishchi snapshot missing")
	}
	years, levels, addresses := 0, 0, 0
	var example *Feature
	for i := 0; i < ext.manifest.Count; i++ {
		f, ok := ext.feature(i)
		if !ok || base.hasIDLocal(f.ID) || f.Properties.DistrictID != "mytishchi" {
			t.Fatal("invalid extension ID", i)
		}
		if f.Properties.Address != "" {
			addresses++
			if !mytishchiQualified(f.Properties.Address) {
				t.Fatal(f.Properties.Address)
			}
		}
		if f.Properties.Reported["years"].Value != "" {
			years++
		}
		if f.Properties.Reported["floors"].Value != "" {
			levels++
		}
		if example == nil && f.Properties.Reported["years"].Value != "" && f.Properties.Reported["floors"].Value != "" && f.Properties.Address != "" {
			if hit, ok := ext.lookup(f.Properties.Address); ok && hit.ID == f.ID {
				example = f
			}
		}
	}
	if years != 840 || levels != 1581 || addresses != 3708 || example == nil {
		t.Fatal(years, levels, addresses, example)
	}
	d, ok := m.Lookup("msk", example.Properties.Address)
	if !ok || d.ID != example.ID || d.Sources[0].Snapshot != ext.manifest.Snapshot {
		t.Fatal(d, ok)
	}
	for _, field := range []string{"years", "floors"} {
		got := d.BuildingFacts[field]
		if got.Value != example.Properties.Reported[field].Value || got.Confidence != "source_reported" {
			t.Fatal(field, got)
		}
	}
	if target, ok := m.unifiedTarget("msk", d.ID, index, nil); !ok || target.reason != "" || target.req.Locality != MytishchiLocality || mytishchiQualified(target.req.Address) {
		t.Fatal("search for facts is closed", target.reason, target.req.Address, ok)
	}
	if _, reason := m.photoIdentity(d); reason != "unsupported_locality" {
		t.Fatal("photo scope leaked", reason)
	}
	if r := m.Features("msk", example.box, 17); len(r.Features) == 0 {
		t.Fatal("real footprint missing")
	}
	t.Logf("Mytishchi: %d contours, %d addresses, %d year/floor-history fields (%d/%d); sample %s", ext.manifest.Count, addresses, ext.manifest.KnownCount, years, levels, example.Properties.Address)
}
