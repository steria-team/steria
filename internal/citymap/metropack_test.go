package citymap

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func writeMetroSynthetic(t *testing.T, dir, city string, count int) string {
	t.Helper()
	path := filepath.Join(dir, city+".geojson")
	f, e := os.Create(path)
	if e != nil {
		t.Fatal(e)
	}
	w := bufio.NewWriterSize(f, 64<<10)
	fmt.Fprint(w, `{"type":"FeatureCollection","features":[`)
	origin := metroCities[city].Bounds
	for i := 0; i < count; i++ {
		if i > 0 {
			fmt.Fprint(w, ",")
		}
		n := i + 1
		x := origin[0] + .01 + float64(i%800)*.0001
		y := origin[1] + .01 + float64(i/800)*.0001
		if city == "bangkok" {
			x = 100.48 + float64(i%100)*.0001
			y = 13.73 + float64(i/100)*.0001
		}
		name := fmt.Sprintf("Building %07d", n)
		if i < 2 {
			name = "Duplicate"
		}
		id := fmt.Sprintf("%s-osm-way-%d", city, n)
		fmt.Fprintf(w, `{"type":"Feature","id":%q,"geometry":{"type":"Polygon","coordinates":[[[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f],[%.7f,%.7f]]]},"properties":{"name":%q,"address":%q,"source":"OpenStreetMap","source_url":%q}}`, id, x, y, x+.00005, y, x+.00005, y+.00005, x, y+.00005, x, y, name, fmt.Sprintf("Street %07d", n), fmt.Sprintf("https://www.openstreetmap.org/way/%d", n))
	}
	fmt.Fprint(w, "]}")
	if e = w.Flush(); e != nil {
		t.Fatal(e)
	}
	if e = f.Close(); e != nil {
		t.Fatal(e)
	}
	return path
}
func TestMetroDiskPackStress(t *testing.T) {
	count := 2000
	if raw := os.Getenv("METRO_STRESS_COUNT"); raw != "" {
		n, e := strconv.Atoi(raw)
		if e != nil || n < 2000 || n > 390000 {
			t.Fatal("invalid stress count")
		}
		count = n
	}
	dir := t.TempDir()
	input := writeMetroSynthetic(t, dir, "msk", count)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: input, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if m.CityAvailable("msk") {
		t.Fatal("metro must be disabled before opt-in")
	}
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	runtime.GC()
	runtime.ReadMemStats(&after)
	if after.Alloc > before.Alloc+8<<20 {
		t.Fatalf("runtime metadata heap grew %d bytes", after.Alloc-before.Alloc)
	}
	if len(m.indexes) != 2 || m.metro["msk"].manifest.Count != count || len(m.Cities()) != 3 {
		t.Fatal(m.Cities(), len(m.indexes))
	}
	t.Logf("disk pack %d features; runtime live heap delta %d bytes", count, int64(after.Alloc)-int64(before.Alloc))
	if _, ok := m.Feature("bangkok", "msk-osm-way-1"); ok {
		t.Fatal("cross-city")
	}
	f, ok := m.Feature("msk", "msk-osm-way-1")
	if !ok || f.Properties.Address != "Street 0000001" {
		t.Fatal(f, ok)
	}
	b := Bounds{f.box[0] - .00001, f.box[1] - .00001, f.box[2] + .003, f.box[3] + .003}
	got := m.Features("msk", b, 17)
	if len(got.Features) == 0 || len(got.Features) > 500 {
		t.Fatal(len(got.Features))
	}
	// The app loads several squares at once: a short queue, not empty answers.
	var busy sync.WaitGroup
	for range 12 {
		busy.Add(1)
		go func() {
			defer busy.Done()
			if r := m.Features("msk", b, 17); len(r.Features) != len(got.Features) {
				t.Errorf("parallel request: %d buildings, want %d", len(r.Features), len(got.Features))
			}
		}()
	}
	busy.Wait()
	if r := m.Features("msk", b, 12); len(r.Features) != 0 {
		t.Fatal(r)
	}
	if r := m.Features("msk", Bounds{36.8, 55.1, 37.9, 56.1}, 17); !r.Truncated || len(r.Features) != 0 {
		t.Fatal(r)
	}
	if _, ok := m.Lookup("msk", "Duplicate"); ok {
		t.Fatal("ambiguous lookup resolved")
	}
	if _, ok := m.Lookup("msk", "Street 0000001"); !ok {
		t.Fatal("unique address not found")
	}
	suggestions := m.Suggest("msk", "Duplicate")
	if len(suggestions) != 2 || suggestions[0].FeatureID == suggestions[1].FeatureID {
		t.Fatal(suggestions)
	}
	for _, s := range suggestions {
		if d, ok := m.Lookup("msk", s.Query); !ok || d.ID != s.FeatureID {
			t.Fatal(s, d)
		}
	}
	if _, code, _ := m.StartAlgorithmAccuracy(context.Background(), "msk", "msk-osm-way-1", "owner", true, "managed", "strict"); code != 503 {
		t.Fatal("new city paid request", code)
	}
}
func TestMetroPackCorruptionAndCityIsolation(t *testing.T) {
	dir := t.TempDir()
	for _, city := range []string{"msk", "bangkok"} {
		input := writeMetroSynthetic(t, dir, city, 10)
		if e := BuildMetroPack(PackBuildOptions{City: city, Input: input, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
			t.Fatal(e)
		}
	}
	p := filepath.Join(dir, "msk.pack", "entries.bin")
	f, e := os.OpenFile(p, os.O_WRONLY, 0600)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = f.WriteAt([]byte("corrupt"), 0); e != nil {
		t.Fatal(e)
	}
	f.Close()
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e == nil || !strings.Contains(e.Error(), "msk") {
		t.Fatal(e)
	}
	if m.CityAvailable("msk") || !m.CityAvailable("bangkok") || !m.CityAvailable("spb") || !m.CityAvailable("samui") {
		t.Fatal(m.Cities())
	}
	if _, ok := m.Detail("msk", "msk-osm-way-1"); ok {
		t.Fatal("corrupt city served")
	}
	b, ok := m.Detail("bangkok", "bangkok-osm-way-1")
	if !ok || b.Name != "Duplicate" || b.Info["name"].Confidence != "source_reported" || b.Info["name"].IsVerified() {
		t.Fatal(b)
	}
	raw, _ := json.Marshal(b)
	if strings.Contains(string(raw), `"illustration":`) || strings.Contains(string(raw), `"purpose_url":`) {
		t.Fatal("paid path advertised")
	}
}

func TestMetroActualBangkokPack(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual pack not provided")
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	d := m.metro["bangkok"]
	if d == nil || d.manifest.Count != 20803 || d.manifest.KnownCount != 6 || d.manifest.SiteCount < 500 {
		t.Fatal(d)
	}
	postal, ok := m.Detail("bangkok", "bangkok-osm-way-231293478")
	if !ok || postal.Info["years"].Value != "1935–1939" || postal.Info["years"].IsVerified() || postal.Info["original_purpose"].Value == "" {
		t.Fatal(postal)
	}
	site, ok := m.Detail("bangkok", "bangkok-osm-way-680735864")
	if !ok || site.SiteScope != "site" || site.Info["years"].Value != "" || site.SiteInfo["purpose"].Value == "" {
		t.Fatal(site)
	}
	feed, total, _ := m.HouseFeed("bangkok", 0, 20)
	if total != 6 || len(feed) != 6 {
		t.Fatal(total, len(feed))
	}
	s := m.Suggest("bangkok", "Grand Postal")
	if len(s) == 0 || s[0].FeatureID != "bangkok-osm-way-231293478" {
		t.Fatal(s)
	}
	sites := m.OSMSearch("bangkok", "coffee", 20)
	if len(sites) == 0 {
		t.Fatal("no Bangkok coffee site anchors")
	}
	first := sites[0]
	identity, ok := m.OSMDetail("bangkok", first.FeatureID)
	if !ok || identity.Scope != "site" || identity.Decision != "accepted" || identity.SourceID != first.Identity.SourceID {
		t.Fatal(first, identity)
	}
	if detail, ok := m.Detail("bangkok", first.FeatureID); !ok || len(detail.SiteInfo) == 0 {
		t.Fatal(detail)
	}
	r := m.Features("bangkok", Bounds{100.51, 13.716, 100.53, 13.735}, 17)
	if len(r.Features) == 0 || len(r.Features) > 500 {
		t.Fatal(len(r.Features))
	}
	t.Logf("Bangkok pack: %d features, %d building source records, %d scoped sites", d.manifest.Count, d.manifest.KnownCount, d.manifest.SiteCount)
}

func TestMetroActualMoscowPack(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual pack not provided")
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	d := m.metro["msk"]
	if d == nil {
		t.Skip("Moscow pack not provided")
	}
	if d.manifest.Count != 290204 || d.manifest.KnownCount <= 0 {
		t.Fatal(d.manifest.Count, d.manifest.KnownCount)
	}
	feed, total, next := m.HouseFeed("msk", 0, 20)
	if total != d.manifest.KnownCount || len(feed) != 20 || next == nil {
		t.Fatal(total, len(feed), next)
	}
	reported := 0
	for _, h := range feed {
		if h.CityID != "msk" || !strings.HasPrefix(h.ID(), "msk-") || h.Photo != nil || h.Illustration != "" {
			t.Fatal(h)
		}
		for _, fact := range h.ResearchInfo {
			if fact.Source.Title == "© how-old-is-this.house, 2024" {
				reported++
				if fact.Confidence != "source_reported" || fact.IsVerified() || fact.Source.SourceID == "" || fact.Source.Match == "" || fact.Source.License != "ODbL-1.0" {
					t.Fatal(fact)
				}
			}
		}
	}
	if reported == 0 {
		t.Fatal("no sourced historical fields")
	}
	r := m.Features("msk", Bounds{37.60, 55.74, 37.63, 55.76}, 17)
	if len(r.Features) == 0 || len(r.Features) > 500 {
		t.Fatal(len(r.Features))
	}
	t.Logf("Moscow pack: %d features, %d exact sourced cards, %d sample historical fields", d.manifest.Count, d.manifest.KnownCount, reported)
}
