package citymap

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

const diskTestSnapshot = "2026-12-26T00:00:00Z"

func buildDiskFixture(t *testing.T, root, city string, count int) {
	t.Helper()
	input := writeMetroSynthetic(t, t.TempDir(), city, count)
	if err := BuildMetroPack(PackBuildOptions{City: city, Input: input, OutputDir: root, Snapshot: diskTestSnapshot}); err != nil {
		t.Fatal(err)
	}
}

func TestMetroDiskManifestLimits(t *testing.T) {
	root := t.TempDir()
	buildDiskFixture(t, root, "msk", 2)
	dir := filepath.Join(root, "msk.pack")
	original, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name   string
		change func(*packManifest)
		want   string
	}{
		{"unknown version", func(m *packManifest) { m.Version++ }, "invalid pack manifest"},
		{"wrong city", func(m *packManifest) { m.City = "bangkok" }, "invalid pack manifest"},
		{"wrong coverage", func(m *packManifest) { m.Coverage = "" }, "invalid pack manifest"},
		{"empty", func(m *packManifest) { m.Count = 0 }, "invalid pack manifest"},
		{"too many buildings", func(m *packManifest) { m.Count = diskMaxCount + 1 }, "invalid pack manifest"},
		{"negative known count", func(m *packManifest) { m.KnownCount = -1 }, "invalid pack manifest"},
		{"too many known buildings", func(m *packManifest) { m.KnownCount = m.Count + 1 }, "invalid pack manifest"},
		{"missing inventory entry", func(m *packManifest) { delete(m.Files, "postings.bin") }, "invalid pack manifest"},
		{"no shards", func(m *packManifest) { m.Shards = 0; delete(m.Files, shardName(0)) }, "invalid pack manifest"},
		{"too many shards", func(m *packManifest) {
			m.Shards = diskMaxFiles + 1
			for i := 1; i < m.Shards; i++ {
				m.Files[shardName(i)] = m.Files[shardName(0)]
			}
		}, "invalid pack manifest"},
		{"invalid timestamp", func(m *packManifest) { m.Snapshot = "yesterday" }, "yesterday"},
		{"short footprint digest", func(m *packManifest) { m.FootprintsSHA256 = "00" }, "invalid footprint digest"},
		{"wrong inventory name", func(m *packManifest) {
			m.Files["other.bin"] = m.Files["tiles.bin"]
			delete(m.Files, "tiles.bin")
		}, "invalid expected file"},
		{"oversized index", func(m *packManifest) { m.Files["entries.bin"] = packFile{Size: (512 << 20) + 1} }, "invalid expected file"},
		{"inconsistent entry count", func(m *packManifest) { m.Count++ }, "invalid pack index size"},
		{"inconsistent catalogue count", func(m *packManifest) { m.KnownCount = 1 }, "invalid pack index size"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m packManifest
			if err := json.Unmarshal(original, &m); err != nil {
				t.Fatal(err)
			}
			tc.change(&m)
			writeMetroSidecar(t, dir, "manifest.json", m)
			d, err := openDiskCity(root, "msk")
			if d != nil {
				d.close()
				t.Fatal("opened invalid pack")
			}
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("openDiskCity error = %v, want %q", err, tc.want)
			}
		})
	}
}

func TestMetroDiskShardSizeLimit(t *testing.T) {
	root := t.TempDir()
	buildDiskFixture(t, root, "msk", 1)
	dir := filepath.Join(root, "msk.pack")
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest packManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	name := shardName(0)
	path := filepath.Join(dir, name)
	for _, size := range []int64{diskShardLimit, diskShardLimit + 1} {
		if err := os.Truncate(path, size); err != nil {
			t.Fatal(err)
		}
		// Keep the inventory consistent so only the physical size limit differs.
		record, err := fileDigest(path)
		if err != nil {
			t.Fatal(err)
		}
		manifest.Files[name] = record
		writeMetroSidecar(t, dir, "manifest.json", manifest)
		d, err := openDiskCity(root, "msk")
		if size == diskShardLimit {
			if err != nil {
				t.Fatalf("shard at size limit: %v", err)
			}
			_, ok := d.byID("msk-osm-way-1")
			d.close()
			if !ok {
				t.Fatal("unreadable feature at allowed shard size")
			}
			continue
		}
		if d != nil {
			d.close()
			t.Fatal("opened oversized data shard")
		}
		if err == nil || !strings.Contains(err.Error(), "oversized data shard") {
			t.Fatalf("oversized shard: %v", err)
		}
	}
}

func TestMetroDiskIncompletePackRecovery(t *testing.T) {
	root := t.TempDir()
	for _, city := range []string{"bangkok", "msk"} {
		buildDiskFixture(t, root, city, 1)
	}
	for _, file := range []string{"entries.bin", "tiles.bin", "postings.bin", "aliases.bin", "alias-data.bin", "known.bin", shardName(0)} {
		t.Run(file, func(t *testing.T) {
			path := filepath.Join(root, "msk.pack", file)
			saved := filepath.Join(t.TempDir(), file)
			if err := os.Rename(path, saved); err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() {
				if err := os.Rename(saved, path); err != nil {
					t.Fatal(err)
				}
			})
			m, err := Load("", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			err = m.EnableMetropolises(root)
			if err == nil || !strings.Contains(err.Error(), "msk") || !strings.Contains(err.Error(), file) {
				t.Fatalf("missing %s: got %v", file, err)
			}
			if m.CityAvailable("msk") || slices.ContainsFunc(m.Cities(), func(c City) bool { return c.ID == "msk" }) {
				t.Fatal("advertised incomplete Moscow pack")
			}
			if f, ok := m.Feature("bangkok", "bangkok-osm-way-1"); !ok || f.Properties.Address != "Street 0000001" {
				t.Fatal("healthy Bangkok pack unreadable")
			}
		})
	}
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.EnableMetropolises(root); err != nil {
		t.Fatal(err)
	}
	if f, ok := m.Feature("msk", "msk-osm-way-1"); !ok || f.Properties.Address != "Street 0000001" {
		t.Fatal("restored Moscow pack unreadable after restart")
	}
}

func TestMetroDiskRetryCompressedImport(t *testing.T) {
	root := t.TempDir()
	source := writeMetroSynthetic(t, t.TempDir(), "msk", 2)
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	options := PackBuildOptions{City: "msk", Input: source + ".gz", OutputDir: root, Snapshot: diskTestSnapshot}
	writeGzip := func(t *testing.T, data []byte) {
		t.Helper()
		var out bytes.Buffer
		w := gzip.NewWriter(&out)
		if _, err := w.Write(data); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(options.Input, out.Bytes(), 0600); err != nil {
			t.Fatal(err)
		}
	}
	duplicate := bytes.ReplaceAll(raw, []byte("msk-osm-way-2"), []byte("msk-osm-way-1"))
	duplicate = bytes.ReplaceAll(duplicate, []byte("/way/2"), []byte("/way/1"))
	for _, tc := range []struct {
		name  string
		input []byte
		want  string
	}{
		{"empty collection", []byte(`{"type":"FeatureCollection","features":[]}`), "empty pack"},
		{"wrong source identity", bytes.Replace(raw, []byte("msk-osm-way-2"), []byte("bangkok-osm-way-2"), 1), "invalid feature identity"},
		{"truncated collection", raw[:len(raw)-2], "unterminated features"},
		{"trailing data", append(bytes.Clone(raw), []byte(" null")...), "trailing geometry data"},
		{"repeated feature ID", duplicate, "duplicate stable feature ID"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			writeGzip(t, tc.input)
			if err := BuildMetroPack(options); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("import error = %v, want %q", err, tc.want)
			}
			if files, err := os.ReadDir(root); err != nil || len(files) != 0 {
				t.Fatalf("failed import left %v in output directory, read error %v", files, err)
			}
		})
	}
	writeGzip(t, raw)
	if err := BuildMetroPack(options); err != nil {
		t.Fatalf("retry: %v", err)
	}
	if err := BuildMetroPack(options); err == nil {
		t.Fatal("reimport replaced published pack")
	}
	d, err := openDiskCity(root, "msk")
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	for i := 1; i <= 2; i++ {
		f, ok := d.byID(fmt.Sprintf("msk-osm-way-%d", i))
		if !ok || f.Properties.Address != fmt.Sprintf("Street %07d", i) {
			t.Fatalf("missing corrected feature %d", i)
		}
	}
}

func TestMetroDiskViewportAndCatalogue(t *testing.T) {
	root := t.TempDir()
	inputDir := t.TempDir()
	source := writeMetroSynthetic(t, inputDir, "msk", 3)
	raw, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	var fc FeatureCollection
	if err := json.Unmarshal(raw, &fc); err != nil {
		t.Fatal(err)
	}
	// The first polygon spans more than 256 tiles. The second spans four
	// tiles; the third shares a tile but lies outside the small viewport.
	fc.Features[0].Geometry.Coordinates = json.RawMessage(`[[[37.55,55.70],[37.65,55.70],[37.65,55.80],[37.55,55.80],[37.55,55.70]]]`)
	fc.Features[1].Geometry.Coordinates = json.RawMessage(`[[[37.599,55.749],[37.601,55.749],[37.601,55.751],[37.599,55.751],[37.599,55.749]]]`)
	fc.Features[2].Geometry.Coordinates = json.RawMessage(`[[[37.602,55.752],[37.603,55.752],[37.603,55.753],[37.602,55.753],[37.602,55.752]]]`)
	large, crossing, outside := fc.Features[0].ID, fc.Features[1].ID, fc.Features[2].ID
	// Force the on-disk ordering to differ from the input order.
	slices.Reverse(fc.Features)
	source = writeMetroSidecar(t, inputDir, "areas.geojson", fc)
	digest, err := fileDigest(source)
	if err != nil {
		t.Fatal(err)
	}
	history := hoithSidecar{Version: 1, City: "msk", Source: "how-old-is-this.house", SourceURL: "https://kontikimaps.ru/how-old/cities250/datasets/",
		License: "ODbL-1.0", Attribution: "Fixture archive", DatasetSnapshot: diskTestSnapshot, FootprintsSHA256: digest.SHA256,
		Records: []hoithRow{
			{FeatureID: outside, SourceFID: 30, Match: "exact_address_geometry", IoU: 1, Years: "1912"},
			{FeatureID: large, SourceFID: 10, Match: "exact_address_geometry", IoU: 1, Years: "1901"},
		}}
	if err := BuildMetroPack(PackBuildOptions{City: "msk", Input: source, OutputDir: root, Snapshot: diskTestSnapshot,
		HOITH: writeMetroSidecar(t, inputDir, "history.json", history)}); err != nil {
		t.Fatal(err)
	}
	m, err := Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.EnableMetropolises(root); err != nil {
		t.Fatal(err)
	}
	view := Bounds{37.5995, 55.7495, 37.6005, 55.7505}
	got := m.Features("msk", view, 17)
	if got.Truncated || len(got.Features) != 2 || got.Features[0].ID != large || got.Features[1].ID != crossing {
		t.Fatalf("overlapping tiles: %+v", got)
	}
	if got.Features[0].Properties.Reported != nil {
		t.Fatal("viewport included detail-only historical records")
	}
	got = m.Features("msk", Bounds{37.63, 55.78, 37.631, 55.781}, 17)
	if got.Truncated || len(got.Features) != 1 || got.Features[0].ID != large {
		t.Fatalf("far corner of large polygon: %+v", got)
	}
	page, total, next := m.HouseFeed("msk", 0, 1)
	if total != 2 || next == nil || *next != 1 || len(page) != 1 || page[0].FeatureID != large || page[0].Years == nil || *page[0].Years != "1901" {
		t.Fatalf("first catalogue page = %+v, total %d, next %v", page, total, next)
	}
	page, total, next = m.HouseFeed("msk", *next, 1)
	if total != 2 || next != nil || len(page) != 1 || page[0].FeatureID != outside || page[0].Years == nil || *page[0].Years != "1912" {
		t.Fatalf("last catalogue page = %+v, total %d, next %v", page, total, next)
	}

	// Simulate a short read after the pack was opened: the last physical
	// record (large) is incomplete, while the other two are still readable.
	path := filepath.Join(root, "msk.pack", shardName(0))
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(path, info.Size()-1); err != nil {
		t.Fatal(err)
	}
	got = m.Features("msk", view, 17)
	if !got.Truncated || len(got.Features) != 1 || got.Features[0].ID != crossing {
		t.Fatalf("short read must return the surviving contour and mark the viewport partial: %+v", got)
	}
	if _, ok := m.Feature("msk", large); ok {
		t.Fatal("served incomplete feature")
	}
	page, total, next = m.HouseFeed("msk", 0, 2)
	if total != 2 || next != nil || len(page) != 1 || page[0].FeatureID != outside {
		t.Fatalf("catalogue after short read = %+v, total %d, next %v", page, total, next)
	}
}

func TestMetroDiskViewportFeatureLimit(t *testing.T) {
	root := t.TempDir()
	buildDiskFixture(t, root, "msk", maxFeatures+1)
	d, err := openDiskCity(root, "msk")
	if err != nil {
		t.Fatal(err)
	}
	defer d.close()
	// Each successive synthetic polygon lies .0001 degrees farther east.
	origin := metroCities["msk"].Bounds
	x, y := origin[0]+.01, origin[1]+.01
	for _, count := range []int{maxFeatures, maxFeatures + 1} {
		view := Bounds{x - .00001, y - .00001, x + float64(count-1)*.0001 + .00006, y + .00006}
		got := d.features(view, 17)
		if len(got.Features) != maxFeatures || got.Truncated != (count > maxFeatures) {
			t.Fatalf("%d buildings in viewport: got %d, truncated %v", count, len(got.Features), got.Truncated)
		}
		ids := make([]string, count)
		for i := range ids {
			ids[i] = fmt.Sprintf("msk-osm-way-%d", i+1)
		}
		slices.Sort(ids)
		for i, f := range got.Features {
			if f.ID != ids[i] {
				t.Fatalf("viewport record %d = %s, want %s", i, f.ID, ids[i])
			}
		}
	}
}

func TestMetroDiskSiteCountBounds(t *testing.T) {
	root := t.TempDir()
	buildDiskFixture(t, root, "msk", 1)

	// One Bangkok contour has both a documented building use and an OSM site.
	input := writeMetroSynthetic(t, root, "bangkok", 1)
	digest, err := fileDigest(input)
	if err != nil {
		t.Fatal(err)
	}
	building := landmarkCard{ID: "hall", Scope: "building", RelatedFootprintID: "bangkok-osm-way-1",
		LinkSemantics: "mapped physical building", Claims: map[string]landmarkClaim{
			"current_use": {Value: json.RawMessage(`"Museum"`), SourceURL: "https://example.org/hall", Publisher: "Fixture archive"},
		}}
	osm := osmSidecar{Version: 1, City: "bangkok", MaskID: "osm:bangkok:historic-river-core", License: "ODbL-1.0",
		Snapshot: diskTestSnapshot, BuildingsSHA256: digest.SHA256, BuildingCount: 1,
		POIs: []osmPOI{{SourceID: "node/123", SourceVersion: 1, Lat: 13.730025, Lon: 100.480025, Name: "Duplicate", Kind: "amenity:cafe"}}}
	if err := BuildMetroPack(PackBuildOptions{City: "bangkok", Input: input, OutputDir: root, Snapshot: diskTestSnapshot,
		Landmarks: writeMetroSidecar(t, root, "landmarks.json", landmarkSidecar{Version: 1, City: "bangkok", Cards: []landmarkCard{building}}),
		OSM:       writeMetroSidecar(t, root, "places.json", osm),
	}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(root, "msk.pack")
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest packManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, count := range []int{0, -1, manifest.Count + 1} {
		t.Run(fmt.Sprintf("msk_site_count_%d", count), func(t *testing.T) {
			manifest.SiteCount = count
			writeMetroSidecar(t, dir, "manifest.json", manifest)
			m, err := Load("", nil)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			err = m.EnableMetropolises(root)
			if count == 0 {
				if err != nil || !m.CityAvailable("msk") {
					t.Fatalf("valid zero site count: available=%t, err=%v", m.CityAvailable("msk"), err)
				}
			} else if err == nil || !strings.Contains(err.Error(), "msk") || m.CityAvailable("msk") {
				t.Fatalf("invalid site count %d: available=%t, err=%v", count, m.CityAvailable("msk"), err)
			}
			d := m.metro["bangkok"]
			if d == nil || d.manifest.Count != 1 || d.manifest.SiteCount != 1 || d.manifest.KnownCount != 1 {
				t.Fatal("expected Bangkok with one contour counted as both site and known")
			}
			if _, ok := m.Feature("bangkok", building.RelatedFootprintID); !ok {
				t.Fatal("Bangkok contour unreadable")
			}
		})
	}
}

func TestMetroDecodeBufferRoundTripConcurrentAndIndependent(t *testing.T) {
	root := t.TempDir()
	buildDiskFixture(t, root, "msk", 12)
	d, e := openDiskCity(root, "msk")
	if e != nil {
		t.Fatal(e)
	}
	defer d.close()
	first, ok := d.byID("msk-osm-way-1")
	if !ok {
		t.Fatal("missing fixture")
	}
	snapshot, e := json.Marshal(first)
	if e != nil {
		t.Fatal(e)
	}
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Go(func() {
			for i := 1; i <= 12; i++ {
				id := fmt.Sprintf("msk-osm-way-%d", i)
				f, ok := d.byID(id)
				if !ok || f.ID != id || f.Properties.Address != fmt.Sprintf("Street %07d", i) || len(f.Geometry.Coordinates) == 0 {
					t.Error("bad reused decode", id)
					return
				}
				// Returned raw geometry must not alias any later scratch buffer or the pack.
				f.Geometry.Coordinates[0] = '!'
			}
		})
	}
	wg.Wait()
	after, e := json.Marshal(first)
	if e != nil || !bytes.Equal(snapshot, after) {
		t.Fatal("earlier result altered by concurrent reuse", e)
	}
	later, ok := d.byID(first.ID)
	if !ok || !bytes.Equal(later.Geometry.Coordinates, first.Geometry.Coordinates) {
		t.Fatal("mutation escaped into pack/another result")
	}
	if len(d.decodeBuffers) > diskDecodeSlots {
		t.Fatal("unbounded scratch retention")
	}
	for len(d.decodeBuffers) > 0 {
		b := <-d.decodeBuffers
		if b.Cap() > diskDecodeRetain || b.Len() != 0 {
			t.Fatal("retained oversized/dirty buffer", b.Cap(), b.Len())
		}
	}
}

func TestMetroDecodeBufferFailsClosedLimitsCRCAndIdentity(t *testing.T) {
	const valid = `{"type":"Feature","id":"msk-osm-way-1","geometry":{"type":"Point","coordinates":[37,55]},"properties":{"source":"OpenStreetMap","name":"Exact"}}`
	encode := func(raw []byte) []byte {
		var b bytes.Buffer
		w := gzip.NewWriter(&b)
		if _, e := w.Write(raw); e != nil {
			t.Fatal(e)
		}
		if e := w.Close(); e != nil {
			t.Fatal(e)
		}
		return b.Bytes()
	}
	raw := []byte(valid)
	exact := append(bytes.Clone(raw), bytes.Repeat([]byte(" "), diskMaxFeature-len(raw))...)
	oversize := append(bytes.Clone(exact), ' ')
	corrupt := encode(raw)
	corrupt[len(corrupt)-8] ^= 0xff
	for _, tc := range []struct {
		name    string
		encoded []byte
		want    bool
	}{
		{"valid small", encode(raw), true}, {"exact decoded cap", encode(exact), true}, {"decoded exceeds cap", encode(oversize), false},
		{"bad crc", corrupt, false}, {"truncated gzip", encode(raw)[:12], false},
		{"wrong feature id", encode([]byte(strings.Replace(valid, "way-1", "way-2", 1))), false},
		{"malformed JSON", encode([]byte("{invalid")), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			indexPath := filepath.Join(dir, "entries.bin")
			dataPath := filepath.Join(dir, "data.bin")
			entry := diskEntry{id: "msk-osm-way-1", shard: 0, offset: 0, length: uint32(len(tc.encoded)), box: Bounds{37, 55, 37, 55}}
			if e := os.WriteFile(indexPath, entry.encode(), 0600); e != nil {
				t.Fatal(e)
			}
			if e := os.WriteFile(dataPath, tc.encoded, 0600); e != nil {
				t.Fatal(e)
			}
			idx, e := os.Open(indexPath)
			if e != nil {
				t.Fatal(e)
			}
			defer idx.Close()
			data, e := os.Open(dataPath)
			if e != nil {
				t.Fatal(e)
			}
			defer data.Close()
			d := &diskCity{manifest: packManifest{City: "msk", Count: 1}, index: idx, data: []*os.File{data}, dataSizes: []int64{int64(len(tc.encoded))}, decodeBuffers: make(chan *bytes.Buffer, diskDecodeSlots)}
			if f, ok := d.feature(0); ok != tc.want || (ok && f.ID != "msk-osm-way-1") {
				t.Fatal("decode result", f, ok)
			}
			for len(d.decodeBuffers) > 0 {
				b := <-d.decodeBuffers
				if b.Cap() > diskDecodeRetain || b.Len() != 0 {
					t.Fatal("oversize retained", b.Cap(), b.Len())
				}
			}
		})
	}
}
