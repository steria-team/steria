package citymap

// Large cities use immutable, precomputed disk indexes. Runtime keeps only
// open read-only files and the manifest in memory; no per-building objects,
// full JSON/geometry decompression, or full search scan on startup.
import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/houses"
)

var metroCities = map[string]City{
	NYCCityID: {ID: NYCCityID, Name: "Нью-Йорк", Lat: 40.758, Lon: -73.985, Zoom: 13, Bounds: Bounds{-74.05, 40.68, -73.90, 40.89}, Coverage: "Манхэттен (Manhattan)", CoverageNote: "Контуры и адреса NYC Open Data; LPC — памятники и исторические районы, не весь город. Первая версия: только Манхэттен. Исторические сведения не подтверждают текущее назначение."},
	"msk":     {ID: "msk", Name: "Москва", Lat: 55.7522, Lon: 37.6156, Zoom: 12, Bounds: Bounds{36.8031012, 55.1421745, 37.9674277, 56.0212238}, Coverage: "Москва, административные границы (OSM relation 102269)", CoverageNote: "Снимок OSM: неполные контуры исключены, полнота относительно реального города не подтверждена."},
	"bangkok": {ID: "bangkok", Name: "Бангкок", Lat: 13.746, Lon: 100.501, Zoom: 13, Bounds: Bounds{100.4616116, 13.7051524, 100.5444745, 13.7728868}, Coverage: "Пять исторических районов у реки Чаупхрая", CoverageNote: "Не весь Бангкок; полнота внутри районов не подтверждена."},
}

func MetroCity(city string) bool { _, ok := metroCities[city]; return ok }

const (
	diskEntryBytes   = 168
	diskTileBytes    = 20
	diskAliasBytes   = 16
	diskShardLimit   = 16 << 20
	diskMaxFeature   = 512 << 10
	diskDecodeRetain = 64 << 10
	diskDecodeSlots  = 2
	diskMaxCount     = 1000000
	diskMaxFiles     = 256
)

type packFile struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}
type packManifest struct {
	Version          int                 `json:"version"`
	City             string              `json:"city"`
	Snapshot         string              `json:"snapshot"`
	Coverage         string              `json:"coverage"`
	Count            int                 `json:"building_count"`
	KnownCount       int                 `json:"known_count"`
	SiteCount        int                 `json:"site_count,omitempty"`
	Shards           int                 `json:"shards"`
	FootprintsSHA256 string              `json:"footprints_sha256"`
	Files            map[string]packFile `json:"files"`
}
type diskEntry struct {
	id     string
	shard  uint32
	offset uint64
	length uint32
	box    Bounds
}

func (e diskEntry) encode() []byte {
	b := make([]byte, diskEntryBytes)
	copy(b[:120], e.id)
	binary.BigEndian.PutUint32(b[120:124], e.shard)
	binary.BigEndian.PutUint64(b[124:132], e.offset)
	binary.BigEndian.PutUint32(b[132:136], e.length)
	for i, v := range e.box {
		binary.BigEndian.PutUint64(b[136+i*8:144+i*8], math.Float64bits(v))
	}
	return b
}
func decodeDiskEntry(b []byte) diskEntry {
	e := diskEntry{id: string(bytes.TrimRight(b[:120], "\x00")), shard: binary.BigEndian.Uint32(b[120:124]), offset: binary.BigEndian.Uint64(b[124:132]), length: binary.BigEndian.Uint32(b[132:136])}
	for i := range e.box {
		e.box[i] = math.Float64frombits(binary.BigEndian.Uint64(b[136+i*8 : 144+i*8]))
	}
	return e
}

type diskCity struct {
	mytishchi                                         *diskCity
	mytishchiBounds                                   Bounds
	isMytishchi                                       bool
	manifest                                          packManifest
	index, tiles, postings, aliases, aliasData, known *os.File
	data                                              []*os.File
	tileCount, aliasCount                             int
	dataSizes                                         []int64
	slots                                             chan struct{}
	gzipReaders                                       sync.Pool
	decodeBuffers                                     chan *bytes.Buffer
	architects                                        map[string][]string
	photoCandidates                                   map[string]mskPhotoCandidate
}

func fileDigest(p string) (packFile, error) {
	if info, e := os.Lstat(p); e != nil || !info.Mode().IsRegular() {
		return packFile{}, errors.New("pack path must be regular file")
	}
	f, e := os.Open(p)
	if e != nil {
		return packFile{}, e
	}
	defer f.Close()
	info, e := f.Stat()
	if e != nil || !info.Mode().IsRegular() {
		return packFile{}, errors.New("invalid pack file")
	}
	h := sha256.New()
	n, e := io.CopyBuffer(h, f, make([]byte, 64<<10))
	if e != nil {
		return packFile{}, e
	}
	if n != info.Size() {
		return packFile{}, errors.New("pack file changed")
	}
	return packFile{n, hex.EncodeToString(h.Sum(nil))}, nil
}
func shardName(n int) string { return fmt.Sprintf("data-%03d.bin", n) }
func openDiskCity(dir, city string, coverage ...string) (*diskCity, error) {
	expectedCoverage := metroCities[city].Coverage
	if len(coverage) > 0 {
		expectedCoverage = coverage[0]
	}
	path := filepath.Join(dir, city+".pack")
	f, e := os.Open(filepath.Join(path, "manifest.json"))
	if e != nil {
		return nil, e
	}
	raw, e := io.ReadAll(io.LimitReader(f, 128<<10))
	f.Close()
	if e != nil {
		return nil, e
	}
	var manifest packManifest
	if json.Unmarshal(raw, &manifest) != nil || manifest.Version != 1 || manifest.City != city ||
		manifest.Count < 1 || manifest.Count > diskMaxCount ||
		manifest.KnownCount < 0 || manifest.KnownCount > manifest.Count ||
		manifest.SiteCount < 0 || manifest.SiteCount > manifest.Count ||
		manifest.Shards < 1 || manifest.Shards > diskMaxFiles ||
		len(manifest.Files) != manifest.Shards+6 || manifest.Coverage != expectedCoverage {
		return nil, errors.New("invalid pack manifest")
	}
	if raw, e := hex.DecodeString(manifest.FootprintsSHA256); e != nil || len(raw) != 32 {
		return nil, errors.New("invalid footprint digest")
	}
	if _, e := time.Parse(time.RFC3339, manifest.Snapshot); e != nil {
		return nil, e
	}
	d := &diskCity{manifest: manifest, decodeBuffers: make(chan *bytes.Buffer, diskDecodeSlots)}
	open := func(name string) (*os.File, error) {
		expected, ok := manifest.Files[name]
		if !ok || expected.Size < 0 || expected.Size > 512<<20 {
			return nil, errors.New("invalid expected file")
		}
		p := filepath.Join(path, name)
		actual, e := fileDigest(p)
		if e != nil || actual != expected {
			return nil, fmt.Errorf("pack checksum mismatch %s", name)
		}
		return os.Open(p)
	}
	defer func() {
		if e != nil {
			d.close()
		}
	}()
	if d.index, e = open("entries.bin"); e != nil {
		return nil, e
	}
	if d.tiles, e = open("tiles.bin"); e != nil {
		return nil, e
	}
	if d.postings, e = open("postings.bin"); e != nil {
		return nil, e
	}
	if d.aliases, e = open("aliases.bin"); e != nil {
		return nil, e
	}
	if d.aliasData, e = open("alias-data.bin"); e != nil {
		return nil, e
	}
	if d.known, e = open("known.bin"); e != nil {
		return nil, e
	}
	for i := 0; i < manifest.Shards; i++ {
		name := shardName(i)
		var f *os.File
		if f, e = open(name); e != nil {
			return nil, e
		}
		if manifest.Files[name].Size > diskShardLimit {
			f.Close()
			e = errors.New("oversized data shard")
			return nil, e
		}
		d.data = append(d.data, f)
		d.dataSizes = append(d.dataSizes, manifest.Files[name].Size)
	}
	sz := func(name string) int64 { return manifest.Files[name].Size }
	if sz("entries.bin") != int64(manifest.Count)*diskEntryBytes || sz("tiles.bin")%diskTileBytes != 0 || sz("postings.bin")%4 != 0 || sz("aliases.bin")%diskAliasBytes != 0 || sz("known.bin") != int64(manifest.KnownCount)*4 {
		e = errors.New("invalid pack index size")
		return nil, e
	}
	d.tileCount = int(sz("tiles.bin") / diskTileBytes)
	d.aliasCount = int(sz("aliases.bin") / diskAliasBytes)
	return d, nil
}
func (d *diskCity) close() {
	if d.mytishchi != nil {
		d.mytishchi.close()
	}
	for _, f := range append([]*os.File{d.index, d.tiles, d.postings, d.aliases, d.aliasData, d.known}, d.data...) {
		if f != nil {
			f.Close()
		}
	}
}
func (d *diskCity) entry(i int) (diskEntry, bool) {
	if i < 0 || i >= d.manifest.Count {
		return diskEntry{}, false
	}
	var b [diskEntryBytes]byte
	if _, e := d.index.ReadAt(b[:], int64(i)*diskEntryBytes); e != nil {
		return diskEntry{}, false
	}
	a := decodeDiskEntry(b[:])
	if a.shard >= uint32(len(d.data)) || a.length == 0 || a.length > diskMaxFeature || a.offset > uint64(d.dataSizes[a.shard]) || uint64(a.length) > uint64(d.dataSizes[a.shard])-a.offset || !validID.MatchString(a.id) {
		return diskEntry{}, false
	}
	return a, true
}

// The pack remains immutable and each decode owns its scratch buffer until
// json.Unmarshal completes. Fixed channel capacity prevents retained scratch
// from scaling with request concurrency; large records are never retained.
func (d *diskCity) takeDecodeBuffer() *bytes.Buffer {
	select {
	case b := <-d.decodeBuffers:
		return b
	default:
		return &bytes.Buffer{}
	}
}
func (d *diskCity) putDecodeBuffer(b *bytes.Buffer) {
	if b.Cap() > diskDecodeRetain {
		return
	}
	b.Reset()
	select {
	case d.decodeBuffers <- b:
	default:
	}
}
func (d *diskCity) feature(i int) (*Feature, bool) {
	a, ok := d.entry(i)
	if !ok {
		return nil, false
	}
	raw := make([]byte, a.length)
	if _, e := d.data[a.shard].ReadAt(raw, int64(a.offset)); e != nil {
		return nil, false
	}
	// Reuse the DEFLATE window for sequential viewport reads instead of
	// allocating a new ~32KiB history buffer for every small feature.
	var gz *gzip.Reader
	var e error
	if prior := d.gzipReaders.Get(); prior != nil {
		gz = prior.(*gzip.Reader)
		e = gz.Reset(bytes.NewReader(raw))
	} else {
		gz, e = gzip.NewReader(bytes.NewReader(raw))
	}
	if e != nil {
		return nil, false
	}
	decoded := d.takeDecodeBuffer()
	defer d.putDecodeBuffer(decoded)
	_, e = decoded.ReadFrom(io.LimitReader(gz, diskMaxFeature+1))
	_ = gz.Close()
	d.gzipReaders.Put(gz)
	if e != nil || decoded.Len() > diskMaxFeature {
		return nil, false
	}
	var f Feature
	// encoding/json copies strings and RawMessage bytes into the result;
	// nothing returned aliases the scratch buffer.
	if json.Unmarshal(decoded.Bytes(), &f) != nil || f.ID != a.id || !strings.HasPrefix(f.ID, d.manifest.City+"-") {
		return nil, false
	}
	f.box = a.box
	if d.isMytishchi {
		f.Properties.DistrictID = "mytishchi"
		f.metroSnapshot = d.manifest.Snapshot
	}
	f.center = []float64{(a.box[0] + a.box[2]) / 2, (a.box[1] + a.box[3]) / 2}
	return &f, true
}
func (d *diskCity) byID(id string) (*Feature, bool) {
	if f, ok := d.byIDLocal(id); ok {
		return f, true
	}
	if d.mytishchi != nil {
		return d.mytishchi.byIDLocal(id)
	}
	return nil, false
}
func (d *diskCity) hasIDLocal(id string) bool {
	i := sort.Search(d.manifest.Count, func(i int) bool { e, ok := d.entry(i); return !ok || e.id >= id })
	e, ok := d.entry(i)
	return ok && e.id == id
}
func (d *diskCity) byIDLocal(id string) (*Feature, bool) {
	i := sort.Search(d.manifest.Count, func(i int) bool { e, ok := d.entry(i); return !ok || e.id >= id })
	e, ok := d.entry(i)
	if !ok || e.id != id {
		return nil, false
	}
	return d.feature(i)
}
func (d *diskCity) tile(i int) (cell, uint64, uint32, bool) {
	var b [diskTileBytes]byte
	if i < 0 || i >= d.tileCount {
		return cell{}, 0, 0, false
	}
	if _, e := d.tiles.ReadAt(b[:], int64(i)*diskTileBytes); e != nil {
		return cell{}, 0, 0, false
	}
	return cell{int(int32(binary.BigEndian.Uint32(b[:4]))), int(int32(binary.BigEndian.Uint32(b[4:8])))}, binary.BigEndian.Uint64(b[8:16]), binary.BigEndian.Uint32(b[16:20]), true
}
func cellLess(a, b cell) bool { return a.x < b.x || a.x == b.x && a.y < b.y }

var largeTile = cell{math.MinInt32, math.MinInt32}

func (d *diskCity) ordinals(c cell, maxCount int) ([]uint32, bool) {
	i := sort.Search(d.tileCount, func(i int) bool { k, _, _, ok := d.tile(i); return !ok || !cellLess(k, c) })
	k, off, count, ok := d.tile(i)
	if !ok || k != c {
		return nil, false
	}
	if off > uint64(d.manifest.Files["postings.bin"].Size) || uint64(count)*4 > uint64(d.manifest.Files["postings.bin"].Size)-off {
		return nil, true
	}
	n := min(int(count), max(0, maxCount))
	if n == 0 {
		return nil, count > 0
	}
	buf := make([]byte, n*4)
	if _, e := d.postings.ReadAt(buf, int64(off)); e != nil {
		return nil, true
	}
	out := make([]uint32, n)
	for i := range out {
		out[i] = binary.BigEndian.Uint32(buf[i*4 : i*4+4])
	}
	return out, n != int(count)
}

// How long a request waits for a free disk reader before it is refused.
const slotWait = 2 * time.Second

// takeSlot waits for a free disk reader: the app asks for several squares of
// the map at once, and each takes only some tens of milliseconds.
func (d *diskCity) takeSlot() bool {
	select {
	case d.slots <- struct{}{}:
		return true
	default:
	}
	wait := time.NewTimer(slotWait)
	defer wait.Stop()
	select {
	case d.slots <- struct{}{}:
		return true
	case <-wait.C:
		return false
	}
}

func metroCells(b Bounds) (int, int, int, int) {
	const step = .005
	return int(math.Floor(b[0] / step)), int(math.Floor(b[1] / step)), int(math.Floor(b[2] / step)), int(math.Floor(b[3] / step))
}
func (d *diskCity) features(b Bounds, zoom int, retainMetadata ...bool) FeatureCollection {
	out := d.featuresLocal(b, zoom, retainMetadata...)
	if d.mytishchi == nil || zoom < 15 || !b.Valid() || !d.mytishchiBounds.intersects(b) {
		return out
	}
	extra := d.mytishchi.featuresLocal(b, zoom, retainMetadata...)
	out.Truncated = out.Truncated || extra.Truncated
	size := 0
	for _, f := range out.Features {
		size += len(f.Geometry.Coordinates) + len(f.Properties.Name) + len(f.Properties.Address) + 512
	}
	for _, f := range extra.Features {
		size += len(f.Geometry.Coordinates) + len(f.Properties.Name) + len(f.Properties.Address) + 512
		if size > 2<<20 || len(out.Features) >= maxFeatures {
			out.Truncated = true
			break
		}
		out.Features = append(out.Features, f)
	}
	return out
}
func (d *diskCity) featuresLocal(b Bounds, zoom int, retainMetadata ...bool) FeatureCollection {
	out := FeatureCollection{Type: "FeatureCollection", Features: []Feature{}}
	if zoom < 15 || !b.Valid() {
		return out
	}
	if d.slots != nil {
		if !d.takeSlot() {
			out.Truncated = true
			return out
		}
		defer func() { <-d.slots }()
	}
	x, y, X, Y := metroCells(b)
	if (X-x+1)*(Y-y+1) > 500 || b[2]-b[0] > .2 || b[3]-b[1] > .2 {
		out.Truncated = true
		return out
	}
	seen := map[uint32]diskEntry{}
	scanned := 0
	add := func(c cell) {
		ids, trunc := d.ordinals(c, 5000-scanned)
		out.Truncated = out.Truncated || trunc
		for _, i := range ids {
			scanned++
			if _, ok := seen[i]; ok {
				continue
			}
			a, ok := d.entry(int(i))
			if ok && a.box.intersects(b) {
				seen[i] = a
			}
		}
	}
	for i := x; i <= X && scanned < 5000; i++ {
		for j := y; j <= Y && scanned < 5000; j++ {
			add(cell{i, j})
		}
	}
	add(largeTile)
	if scanned >= 5000 {
		out.Truncated = true
	}
	ids := make([]uint32, 0, len(seen))
	for i := range seen {
		ids = append(ids, i)
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	if len(ids) > maxFeatures {
		out.Truncated = true
	}
	size := 0
	for _, i := range ids[:min(maxFeatures, len(ids))] {
		f, ok := d.feature(int(i))
		if !ok {
			out.Truncated = true
			continue
		}
		size += len(f.Geometry.Coordinates) + len(f.Properties.Name) + len(f.Properties.Address) + 512
		if size > 2<<20 {
			out.Truncated = true
			break
		}
		if len(retainMetadata) == 0 || !retainMetadata[0] {
			f.Properties.Reported = nil
			f.Properties.SiteReported = nil
			f.Properties.SiteIdentity = nil
			f.Properties.Aliases = nil
		}
		out.Features = append(out.Features, *f)
	}
	return out
}
func (d *diskCity) alias(i int) (string, int, bool) {
	var b [diskAliasBytes]byte
	if i < 0 || i >= d.aliasCount {
		return "", 0, false
	}
	if _, e := d.aliases.ReadAt(b[:], int64(i)*diskAliasBytes); e != nil {
		return "", 0, false
	}
	off, n, ord := binary.BigEndian.Uint64(b[:8]), binary.BigEndian.Uint32(b[8:12]), binary.BigEndian.Uint32(b[12:16])
	if n == 0 || n > 2400 || ord >= uint32(d.manifest.Count) || off > uint64(d.manifest.Files["alias-data.bin"].Size) || uint64(n) > uint64(d.manifest.Files["alias-data.bin"].Size)-off {
		return "", 0, false
	}
	raw := make([]byte, n)
	if _, e := d.aliasData.ReadAt(raw, int64(off)); e != nil || !utf8.Valid(raw) {
		return "", 0, false
	}
	return string(raw), int(ord), true
}
func (d *diskCity) lowerAlias(q string) int {
	return sort.Search(d.aliasCount, func(i int) bool { k, _, ok := d.alias(i); return !ok || k >= q })
}
func (d *diskCity) lookup(q string) (*Feature, bool) {
	if d.mytishchi != nil && mytishchiQualified(q) {
		return d.mytishchi.lookupLocal(mytishchiQuery(q))
	}
	return d.lookupLocal(q)
}
func (d *diskCity) lookupLocal(q string) (*Feature, bool) {
	if !safeMetroLabel(q, 600) {
		return nil, false
	}
	q = metroSearchKey(d.manifest.City, q)
	k, i, ok := d.alias(d.lowerAlias(q))
	if !ok || k != q {
		return nil, false
	}
	return d.feature(i)
}
func (d *diskCity) suggest(q string) []SearchSuggestion {
	if d.mytishchi != nil && mytishchiQualified(q) {
		return d.mytishchi.suggestLocal(mytishchiQuery(q))
	}
	return d.suggestLocal(q)
}
func (d *diskCity) suggestLocal(q string) []SearchSuggestion {
	out := []SearchSuggestion{}
	if !safeMetroLabel(q, 100) {
		return out
	}
	q = metroSearchKey(d.manifest.City, q)
	if q == "" || utf8.RuneCountInString(q) > 100 {
		return out
	}
	start := d.lowerAlias(q)
	seen := map[int]bool{}
	for n := start; n < min(start+128, d.aliasCount); n++ {
		k, i, ok := d.alias(n)
		if !ok || !strings.HasPrefix(k, q) {
			break
		}
		if seen[i] {
			continue
		}
		f, ok := d.feature(i)
		if !ok {
			continue
		}
		seen[i] = true
		name, address := f.Properties.Name, f.Properties.Address
		if name == "" {
			name = f.Properties.Reported["name"].Value
		}
		if address == "" {
			address = f.Properties.Reported["address"].Value
		}
		title, sub := name, address
		if title == "" {
			title, sub = sub, ""
		}
		if title == "" {
			continue
		}
		out = append(out, SearchSuggestion{Suggestion: houses.Suggestion{Type: "house", Title: title, Subtitle: sub, Query: k}, FeatureID: f.ID, CityID: d.manifest.City, Name: name, Address: address})
		if len(out) == 6 {
			break
		}
	}
	return out
}

func (d *diskCity) siteSearch(q string, limit int) []OSMSearchResult {
	out := []OSMSearchResult{}
	if !safeMetroLabel(q, 120) || utf8.RuneCountInString(strings.TrimSpace(q)) < 2 {
		return out
	}
	prefix := "\x01site/" + searchKey(q)
	start := d.lowerAlias(prefix)
	seen := map[int]bool{}
	for n := start; n < min(start+256, d.aliasCount); n++ {
		key, i, ok := d.alias(n)
		if !ok || !strings.HasPrefix(key, prefix) {
			break
		}
		if seen[i] {
			continue
		}
		f, ok := d.feature(i)
		if !ok || f.Properties.SiteIdentity == nil {
			continue
		}
		seen[i] = true
		out = append(out, OSMSearchResult{FeatureID: f.ID, Identity: *f.Properties.SiteIdentity, Lat: f.center[1], Lon: f.center[0]})
		if len(out) >= min(max(limit, 1), 100) {
			break
		}
	}
	return out
}
