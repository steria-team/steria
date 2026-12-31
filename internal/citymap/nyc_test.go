package citymap

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

const nycTestSnapshot = "2026-12-31T03:32:00Z"

func nycFixture(t *testing.T) *Map {
	t.Helper()
	dir := t.TempDir()
	if err := BuildMetroPack(PackBuildOptions{City: NYCCityID, Input: "testdata/nyc/buildings.geojson", OutputDir: dir, Snapshot: nycTestSnapshot}); err != nil {
		t.Fatal(err)
	}
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(m.Close)
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestNYCSharedCardAndAddress(t *testing.T) {
	m := nycFixture(t)
	if !m.CityAvailable("nyc") || m.CityAvailable("msk") {
		t.Fatal("wrong availability")
	}
	for _, q := range []string{"350 5th Ave", "350 Fifth Avenue", "350 5 AVE, Manhattan", "Manhattan, 350 Fifth Avenue", "Empire State Building"} {
		d, ok := m.Lookup("nyc", q)
		if !ok || d.ID != "nyc-oti-778052" {
			t.Fatalf("lookup %q: %v %+v", q, ok, d)
		}
		h := d.House.(houses.House)
		if h.CityID != "nyc" || h.FeatureID != d.ID || !strings.HasPrefix(h.ID(), "nyc-") || !houses.MapHouseID(h.ID()) || !h.RequiresLicensedPhoto() || h.CanGenerateIllustration() {
			t.Fatal("wrong city-scoped house", h)
		}
		if h.BuildingFacts["years"].Value != "1929 - 1931" ||
			h.BuildingFacts["years"].Confidence != "source_reported" ||
			h.ResearchInfo["years"].Precision != "construction_year_range" ||
			h.ResearchInfo["years"].IsVerified() || h.BuildingFacts["architect"].Value != "Shreve, Lamb & Harmon [William Lamb]" ||
			h.BuildingFacts["architect"].Sources[0].Precision != "architect_or_builder" ||
			h.BuildingFacts["style"].Value != "Art Deco" || h.BuildingFacts["address"].Sources[0].Source.URL != nycAddressURL ||
			h.BuildingFacts["name"].Sources[0].Source.URL != nycLandmarksURL {
			t.Fatal("bad canonical facts", h.BuildingFacts)
		}
		if h.Purpose == nil || h.Purpose.Now != "" || h.Purpose.Was != "Commercial, offices" ||
			h.BuildingFacts["purpose"].Value != "" || h.ResearchInfo["historical_secondary_use"].Value != "Commercial, offices and stores" ||
			h.BuildingFacts["original_purpose"].Value != "Commercial, offices" || h.Purpose.AI {
			t.Fatal("historical secondary/original use promoted to current", h.Purpose, h.BuildingFacts)
		}
		for _, s := range h.ResearchSources {
			if strings.Contains(strings.ToLower(s.Title), "openstreetmap") || s.License != nycTerms || s.LicenseURL != nycTermsURL || s.Snapshot == "" {
				t.Fatal("bad NYC source", s)
			}
		}
	}
	for _, q := range []string{"350 Fifth Avenue, Brooklyn", "350 Fifth Avenue, Queens", "350-352 Fifth Avenue", "351 Fifth Avenue", "350 Fifth Avenue unit 1"} {
		if _, ok := m.Lookup("nyc", q); ok {
			t.Fatalf("ambiguous or cross borough address accepted %q", q)
		}
	}
	if _, ok := m.Lookup("spb", "350 Fifth Avenue"); ok {
		t.Fatal("cross-city search")
	}
	for _, q := range []string{"350 Fifth", "350 5th Ave", "Empire State"} {
		rows := m.Suggest("nyc", q)
		if len(rows) == 0 || rows[0].FeatureID != "nyc-oti-778052" || rows[0].CityID != "nyc" {
			t.Fatalf("suggest %q: %+v", q, rows)
		}
	}
	ordinary, ok := m.Detail("nyc", "nyc-oti-830792")
	if !ok || ordinary.Status != "known" || ordinary.Info["years"].Value != "1889 - 1890" || ordinary.Info["architect"].Value == "" {
		t.Fatal(ordinary)
	}
	rear, ok := m.Detail("nyc", "nyc-oti-397738")
	if !ok || rear.Info["years"].Value != "Pre-1854" || rear.Info["years"].Precision != "approximate" || rear.Info["architect"].Value != "" || rear.Info["style"].Value != "" {
		t.Fatal("approximate or missing details lost", rear)
	}
	unknown, ok := m.Detail("nyc", "nyc-oti-504294")
	if !ok || unknown.Status != "metadata_only" || unknown.Info["architect"].Value != "" || unknown.Info["years"].Value != "" || unknown.Info["original_purpose"].Value != "" {
		t.Fatal("unmatched invented facts", unknown)
	}
	feed, total, _ := m.HouseFeed("nyc", 0, 20)
	if total != 3 || len(feed) != 3 {
		t.Fatal("address-only records leaked into historical feed", total, len(feed))
	}
	if _, ok := m.Detail("bangkok", "nyc-oti-778052"); ok {
		t.Fatal("cross-city ID")
	}
	r := m.Features("nyc", Bounds{-73.99, 40.745, -73.98, 40.751}, 17)
	found := false
	for _, f := range r.Features {
		if f.ID == "nyc-oti-778052" {
			found = f.Properties.Source == nycGeometryName && f.Properties.SourceURL == nycGeometryURL && f.Properties.HasInfo
		}
	}
	if !found {
		t.Fatal("Empire State contour missing", r)
	}
}

func TestNYCImportRejectsForgedProvenance(t *testing.T) {
	raw, err := os.ReadFile("testdata/nyc/buildings.geojson")
	if err != nil {
		t.Fatal(err)
	}
	var catalog FeatureCollection
	if err = json.Unmarshal(raw, &catalog); err != nil {
		t.Fatal(err)
	}
	var f Feature
	for _, one := range catalog.Features {
		if one.ID == "nyc-oti-778052" {
			f = one
			break
		}
	}
	for _, tc := range []struct {
		name  string
		alter func(*Feature)
	}{
		{"osm masquerade", func(f *Feature) { f.Properties.Source = "OpenStreetMap" }},
		{"unverified as verified", func(f *Feature) {
			v := f.Properties.Reported["years"]
			yes := true
			v.Verified = &yes
			f.Properties.Reported["years"] = v
		}},
		{"current use from historic field", func(f *Feature) { f.Properties.Reported["purpose"] = f.Properties.Reported["historical_secondary_use"] }},
		{"temporary tax lot identifier", func(f *Feature) {
			v := f.Properties.Reported["years"]
			v.Source.SourceID = "BIN:1900001;BBL:1000000001"
			f.Properties.Reported["years"] = v
		}},
		{"wrong license", func(f *Feature) {
			v := f.Properties.Reported["name"]
			v.Source.License = "CC0"
			f.Properties.Reported["name"] = v
		}},
		{"arbitrary title", func(f *Feature) { f.Properties.Name = "Fabricated Condo" }},
		{"invalid stable ID", func(f *Feature) { f.ID = "nyc-osm-way-1" }},
		{"unknown source", func(f *Feature) {
			v := f.Properties.Reported["address"]
			v.Source.URL = "https://example.org"
			f.Properties.Reported["address"] = v
		}},
		{"fake historical feed", func(f *Feature) { f.Properties.HasInfo = false }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copyRaw, _ := json.Marshal(f)
			var c Feature
			if err := json.Unmarshal(copyRaw, &c); err != nil {
				t.Fatal(err)
			}
			tc.alter(&c)
			if err := validateNYCFeature(metroCities["nyc"], &c); err == nil {
				t.Fatal("accepted invalid NYC source")
			}
		})
	}
}

func TestNYCFreePhotoAndPaidGate(t *testing.T) {
	t.Setenv("MAP_NYC_PAID_DRAWINGS_ENABLED", "false")
	m := nycFixture(t)
	calls := make(chan ResearchRequest, 2)
	provider := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls <- req
		if !req.PhotoOnly || !req.ExplicitPhoto || req.AllowYandexPhotoDiscovery || req.PurposeOnly {
			t.Error("paid/non-photo call from NYC", req)
		}
		return ResearchResult{PhotoAttempted: true, Photo: &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/Test.jpg/960px-Test.jpg", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg", Author: "Fixture Author", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: time.Now().UTC().Format(time.RFC3339), Lat: req.Lat, Lon: req.Lon}}, nil
	}
	if err := m.EnableFullResearch(t.TempDir(), 10, 10, provider); err != nil {
		t.Fatal(err)
	}
	m.EnablePurposeSearch()
	d, _ := m.Detail("nyc", "nyc-oti-778052")
	if d.PhotoSearchAvailable == nil || !*d.PhotoSearchAvailable || *d.AutoPhotoAvailable || *d.PurposeSearchAvailable {
		t.Fatal("NYC capabilities", d)
	}
	for _, c := range m.Cities() {
		if c.ID == "nyc" && (*c.ResearchEnabled || *c.PurposeSearchEnabled || *c.AutoPhotoEnabled || *c.IllustrationEnabled || !*c.PhotoSearchEnabled) {
			t.Fatal(c)
		}
	}
	if _, code, _ := m.StartAutomaticPhoto("nyc", d.ID, "user"); code != 200 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartYandexPhoto("nyc", d.ID, "owner", true); code != 200 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartPurpose("nyc", d.ID, "owner", true); code != 503 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartAlgorithm(context.Background(), "nyc", d.ID, "owner", true, "classic"); code != 503 {
		t.Fatal(code)
	}
	if h, ok := m.ApproximateCandidate(d); !ok || h.ApproximateIdentity || h.CanGenerateIllustration() {
		t.Fatal("disabled paid draw", h, ok)
	}
	select {
	case r := <-calls:
		t.Fatal("unexpected provider call", r)
	default:
	}
	if _, code, err := m.StartPhoto("nyc", d.ID, "user", false); code != 202 || err != nil {
		t.Fatal(code, err)
	}
	select {
	case req := <-calls:
		if req.Address != "350 5 ave" || req.Name != "Empire State Building" || req.City != "nyc" || req.PhotoSnapshot != nycTestSnapshot {
			t.Fatal(req)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("photo job not started")
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, _ = m.Detail("nyc", d.ID)
		if d.PhotoStatus == "ready" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	h := d.House.(houses.House)
	if h.Photo == nil || h.CanGenerateIllustration() {
		t.Fatal("photo permitted paid drawing despite disabled gate", h)
	}
	if h2, ok := m.HouseByID(h.ID()); !ok || h2.FeatureID != d.ID || h2.Photo == nil {
		t.Fatal("photo map ID", h2, ok)
	}
	t.Setenv("MAP_NYC_PAID_DRAWINGS_ENABLED", "true")
	d, _ = m.Detail("nyc", d.ID)
	if h, ok := m.ApproximateCandidate(d); !ok || !h.ApproximateIdentity || !h.CanGenerateIllustration() {
		t.Fatal("explicit config should allow known building", h, ok)
	}
	select {
	case r := <-calls:
		t.Fatal("config/GET started provider", r)
	default:
	}
}

func unpackNYCTransport(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	parts, err := filepath.Glob("../../map-data/nyc.pack.tar.gz.part*")
	if err != nil || len(parts) == 0 {
		t.Fatal("NYC transport missing", err)
	}
	h := sha256.New()
	var files []*os.File
	var readers []io.Reader
	for _, part := range parts {
		f, err := os.Open(part)
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, f)
		readers = append(readers, f)
	}
	defer func() {
		for _, f := range files {
			f.Close()
		}
	}()
	source := io.TeeReader(io.MultiReader(readers...), h)
	g, err := gzip.NewReader(source)
	if err != nil {
		t.Fatal(err)
	}
	defer g.Close()
	tr := tar.NewReader(g)
	for {
		v, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(v.Name, "nyc.pack/") {
			t.Fatal("unexpected archive path", v.Name)
		}
		p := filepath.Join(root, v.Name)
		if filepath.Dir(p) != root && filepath.Dir(p) != filepath.Join(root, "nyc.pack") {
			t.Fatal("unsafe path", v.Name)
		}
		if v.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(p, 0755); err != nil {
				t.Fatal(err)
			}
		} else if v.Typeflag == tar.TypeReg {
			f, err := os.Create(p)
			if err != nil {
				t.Fatal(err)
			}
			_, err = io.Copy(f, tr)
			f.Close()
			if err != nil {
				t.Fatal(err)
			}
		} else {
			t.Fatal("unexpected tar type", v.Typeflag)
		}
	}
	if _, err := io.Copy(io.Discard, g); err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, source); err != nil {
		t.Fatal(err)
	}
	pin, err := os.ReadFile("../../map-data/nyc.pack.tar.gz.sha256")
	if err != nil || strings.Fields(string(pin))[0] != hex.EncodeToString(h.Sum(nil)) {
		t.Fatal("transport checksum mismatch")
	}
	data, err := os.ReadFile("../../map-data/nyc-architects.json")
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(filepath.Join(root, "nyc-architects.json"), data, 0600); err != nil {
		t.Fatal(err)
	}
	return root
}

// Verify actual immutable transport, all real-size records and source counts
// without network or AI. Short/race suite exercises small real fixtures.
func vmRSSKiB() int {
	raw, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return -1
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			v := strings.Fields(line)
			if len(v) >= 2 {
				n, _ := strconv.Atoi(v[1])
				return n
			}
		}
	}
	return -1
}

func TestNYCActualPack(t *testing.T) {
	if testing.Short() {
		t.Skip("real 45014-building transport")
	}
	dir := unpackNYCTransport(t)
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	beforeRSS := vmRSSKiB()
	if err = m.EnableMetropolises(dir); err != nil {
		t.Fatal(err)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	t.Logf("NYC process RSS KiB %d -> %d", beforeRSS, vmRSSKiB())
	t.Logf("NYC steady heap allocation %d -> %d (delta %+d)", before.HeapAlloc, after.HeapAlloc, int64(after.HeapAlloc)-int64(before.HeapAlloc))
	if int64(after.HeapAlloc)-int64(before.HeapAlloc) > 12<<20 {
		t.Fatal("unexpectedly large static NYC heap")
	}
	d := m.metro["nyc"]
	if d == nil || d.manifest.Count != 45014 || d.manifest.KnownCount != 10044 || d.manifest.FootprintsSHA256 != "958ca7b6221c391b321ed3fa4e06a066e2a35a87f0b389c66d06af5daf3dd3f6" || d.architects == nil {
		t.Fatal("invalid real NYC pack")
	}
	counts := map[string]int{}
	for i := 0; i < d.manifest.Count; i++ {
		f, ok := d.feature(i)
		if !ok {
			t.Fatal("missing feature", i)
		}
		if err := validateNYCFeature(metroCities["nyc"], f); err != nil {
			t.Fatal(err)
		}
		if !f.Properties.HasInfo {
			continue
		}
		for field, fact := range f.Properties.Reported {
			if fact.Source.URL == nycLandmarksURL {
				counts[field]++
			}
		}
		if f.Properties.Reported["years"].Precision == "exact_year" {
			counts["exact_year"]++
		}
	}
	for field, want := range map[string]int{"architect": 8075, "years": 9940, "style": 8509, "original_purpose": 9985, "historical_address": 10044, "historical_secondary_use": 719, "exact_year": 3734} {
		if counts[field] != want {
			t.Fatalf("%s %d want %d", field, counts[field], want)
		}
	}
	works, e := m.ArchitectWorks("nyc", "Shreve, Lamb & Harmon [William Lamb]")
	if e != nil || len(works.Works) == 0 || works.IdentityStatus != "unresolved_source_label" {
		t.Fatal(works, e)
	}
	const concurrent = 3
	var wg sync.WaitGroup
	for i := 0; i < concurrent; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for n := 0; n < 8; n++ {
				f := m.Features("nyc", Bounds{-73.992, 40.745, -73.978, 40.756}, 17)
				if len(f.Features) > maxFeatures {
					t.Error("viewport limit exceeded")
				}
			}
		}()
	}
	wg.Wait()
	if d, ok := m.Lookup("nyc", "41 East 62nd Street"); !ok || d.Info["historical_address"].Value != "41 East 62nd Street" || d.Info["address"].Value != "39 E 62 St, Manhattan" {
		t.Fatal("historical designation alias must preserve separate current registered address", d, ok)
	}
	t.Logf("verified actual data counts and 3 concurrent viewports; process RSS KiB after load: %d", vmRSSKiB())
}
