package citymap

import (
	"bufio"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type PackBuildOptions struct {
	City, Input, OutputDir, Snapshot, HOITH, Landmarks, OSM string
	Mytishchi                                               bool
}
type buildEntry struct {
	diskEntry
	labels []string
	known  bool
	site   bool
}
type buildAlias struct {
	k   string
	ord uint32
}

func openMetroSource(path string) (io.ReadCloser, error) {
	f, e := os.Open(path)
	if e != nil {
		return nil, e
	}
	if strings.HasSuffix(path, ".gz") {
		gz, e := gzip.NewReader(f)
		if e != nil {
			f.Close()
			return nil, e
		}
		return &metroReadCloser{Reader: gz, close: func() error { e := gz.Close(); f.Close(); return e }}, nil
	}
	return f, nil
}

type metroReadCloser struct {
	io.Reader
	close func() error
}

func (r *metroReadCloser) Close() error { return r.close() }
func walkMetroFeatures(reader io.Reader, fn func(*Feature) error) error {
	dec := json.NewDecoder(io.LimitReader(reader, 2<<30))
	tok, e := dec.Token()
	if e != nil || tok != json.Delim('{') {
		return errors.New("invalid geometry collection")
	}
	seen := false
	typ := ""
	count := 0
	for dec.More() {
		name, e := dec.Token()
		if e != nil {
			return e
		}
		switch name {
		case "type":
			if e = dec.Decode(&typ); e != nil {
				return e
			}
		case "features":
			if seen {
				return errors.New("duplicate feature collection")
			}
			seen = true
			tok, e = dec.Token()
			if e != nil || tok != json.Delim('[') {
				return errors.New("invalid features")
			}
			for dec.More() {
				var f Feature
				if e = dec.Decode(&f); e != nil {
					return e
				}
				count++
				if count > diskMaxCount {
					return errors.New("feature limit")
				}
				if e = fn(&f); e != nil {
					return e
				}
			}
			tok, e = dec.Token()
			if e != nil || tok != json.Delim(']') {
				return errors.New("unterminated features")
			}
		default:
			var ignored json.RawMessage
			if e = dec.Decode(&ignored); e != nil {
				return e
			}
		}
	}
	tok, e = dec.Token()
	if e != nil || tok != json.Delim('}') || !seen || typ != "FeatureCollection" {
		return errors.New("invalid feature collection")
	}
	var trailing any
	if e = dec.Decode(&trailing); e != io.EOF {
		return errors.New("trailing geometry data")
	}
	return nil
}

var metroEmail = regexp.MustCompile(`(?i)[a-z0-9._%+\-]+@[a-z0-9.\-]+\.[a-z]{2,}`)

func safeMetroLabel(s string, n int) bool {
	return utf8.ValidString(s) && utf8.RuneCountInString(s) <= n && !metroEmail.MatchString(s) && !strings.ContainsAny(s, "<>") && !strings.Contains(s, "://") && !strings.ContainsFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}
func validateMetroFeature(city City, f *Feature) error {
	if city.ID == NYCCityID {
		return validateNYCFeature(city, f)
	}
	suffix, ok := strings.CutPrefix(f.ID, city.ID+"-osm-")
	kind, num, split := strings.Cut(suffix, "-")
	if f.Type != "Feature" || !validID.MatchString(f.ID) || !ok || !split || kind != "way" && kind != "relation" || num == "" || strings.ContainsFunc(num, func(r rune) bool { return r < '0' || r > '9' }) || f.Properties.Source != "OpenStreetMap" || f.Properties.SourceURL != "https://www.openstreetmap.org/"+kind+"/"+num {
		return fmt.Errorf("invalid feature identity %s", f.ID)
	}
	// Keep valid public brand labels such as "The One @ Khaosan", but
	// drop contact/URL/control fields rather than losing the valid contour.
	if !safeMetroLabel(f.Properties.Name, 400) {
		f.Properties.Name = ""
	}
	if !safeMetroLabel(f.Properties.Address, 600) {
		f.Properties.Address = ""
	}
	if e := f.prepare(); e != nil {
		return fmt.Errorf("invalid geometry %s: %w", f.ID, e)
	}
	if !city.Bounds.intersects(f.box) {
		return fmt.Errorf("feature outside city bounds %s", f.ID)
	}
	f.Properties.LegacyID = ""
	f.Properties.HasInfo = false
	f.Properties.Reported = nil
	f.Properties.SiteReported = nil
	f.Properties.SiteIdentity = nil
	f.Properties.Aliases = nil
	return nil
}
func packLabels(f *Feature) []string {
	name, addr := strings.TrimSpace(f.Properties.Name), strings.TrimSpace(f.Properties.Address)
	list := []string{name, addr}
	if name != "" && addr != "" && searchKey(name) != searchKey(addr) {
		list = append(list, name+" — "+addr)
	}
	list = append(list, f.Properties.Aliases...)
	// Imported historic name/address aliases remain sourced, not canonical.
	fields := []string{"name", "address"}
	if strings.HasPrefix(f.ID, "nyc-oti-") {
		// A precisely linked LPC designation address remains a separate
		// searchable literal; never expand its ranges or overwrite OTI.
		fields = append(fields, "historical_address")
	}
	for _, field := range fields {
		if fact, ok := f.Properties.Reported[field]; ok {
			list = append(list, fact.Value)
		}
	}
	out := []string{}
	seen := map[string]bool{}
	for _, label := range list {
		k := searchKey(label)
		if strings.HasPrefix(f.ID, "nyc-oti-") {
			k = nycSearchKey(label)
		}
		if k != "" && len(k) <= 2400 && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	if x := f.Properties.SiteIdentity; x != nil {
		for _, label := range append([]string{x.Name}, x.Aliases...) {
			k := searchKey(label)
			if k != "" && len(k) <= 2400 {
				out = append(out, "\x01site/"+k)
			}
		}
	}
	return out
}
func writePackFile(dir, name string, fn func(*bufio.Writer) error) error {
	f, e := os.Create(filepath.Join(dir, name))
	if e != nil {
		return e
	}
	w := bufio.NewWriterSize(f, 64<<10)
	e = fn(w)
	if e == nil {
		e = w.Flush()
	}
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e == nil {
		e = closeErr
	}
	return e
}
func writeUint32(w io.Writer, x uint32) error {
	var b [4]byte
	binary.BigEndian.PutUint32(b[:], x)
	_, e := w.Write(b[:])
	return e
}

// BuildMetroPack is an offline builder, not a server startup path. It creates
// an immutable versioned directory; the server verifies every checksum before
// advertising a city. Input is streamed twice only if POI containment is needed.
func BuildMetroPack(o PackBuildOptions) error {
	city, ok := metroCities[o.City]
	if !ok {
		return errors.New("unknown metro city")
	}
	if o.Mytishchi && (o.City != "msk" || o.HOITH != "" || o.Landmarks != "" || o.OSM != "") {
		return errors.New("Mytishchi import accepts only OSM source tags")
	}
	if _, e := time.Parse(time.RFC3339, o.Snapshot); e != nil {
		return errors.New("snapshot must be RFC3339")
	}
	if o.OutputDir == "" || o.Input == "" {
		return errors.New("input/output required")
	}
	target := filepath.Join(o.OutputDir, o.City+".pack")
	if _, e := os.Stat(target); !os.IsNotExist(e) {
		return errors.New("output pack already exists")
	}
	if e := os.MkdirAll(o.OutputDir, 0755); e != nil {
		return e
	}
	tmp, e := os.MkdirTemp(o.OutputDir, ".pack-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(tmp)
	enrich, e := loadMetroEnrichment(o, city)
	if e != nil {
		return e
	}
	if e = enrich.preparePOIs(o, city); e != nil {
		return e
	}
	var entries []buildEntry
	var shard *os.File
	var shardBytes uint64
	shards := 0
	defer func() {
		if shard != nil {
			shard.Close()
		}
	}()
	nextShard := func() error {
		if shard != nil {
			if e := shard.Sync(); e != nil {
				return e
			}
			if e := shard.Close(); e != nil {
				return e
			}
		}
		if shards >= diskMaxFiles {
			return errors.New("too many data shards")
		}
		var e error
		shard, e = os.Create(filepath.Join(tmp, shardName(shards)))
		shards++
		shardBytes = 0
		return e
	}
	input, e := openMetroSource(o.Input)
	if e != nil {
		return e
	}
	defer input.Close()
	hash := sha256.New()
	var compressed bytes.Buffer
	gz, _ := gzip.NewWriterLevel(&compressed, gzip.BestSpeed)
	e = walkMetroFeatures(io.TeeReader(input, hash), func(f *Feature) error {
		if e := validateMetroFeature(city, f); e != nil {
			return e
		}
		if e := enrich.apply(f); e != nil {
			return e
		}
		if o.Mytishchi {
			attachMytishchiOSMTags(f, o.Snapshot)
		}
		f.Properties.OSMTags = nil
		if city.ID == NYCCityID {
			// Address-only OTI points are searchable but not historical feed.
			f.Properties.HasInfo = nycHasLPC(f)
		} else {
			f.Properties.HasInfo = len(f.Properties.Reported) > 0
		}
		raw, e := json.Marshal(f)
		if e != nil || len(raw) > diskMaxFeature {
			return errors.New("oversized feature")
		}
		compressed.Reset()
		gz.Reset(&compressed)
		if _, e = gz.Write(raw); e != nil {
			return e
		}
		if e = gz.Close(); e != nil {
			return e
		}
		data := compressed.Bytes()
		if shard == nil || shardBytes+uint64(len(data)) > diskShardLimit {
			if e = nextShard(); e != nil {
				return e
			}
		}
		if _, e = shard.Write(data); e != nil {
			return e
		}
		entries = append(entries, buildEntry{diskEntry{f.ID, uint32(shards - 1), shardBytes, uint32(len(data)), f.box}, packLabels(f), f.Properties.HasInfo, len(f.Properties.SiteReported) > 0})
		shardBytes += uint64(len(data))
		return nil
	})
	if e != nil {
		return e
	}
	if shard != nil {
		if e = shard.Sync(); e != nil {
			return e
		}
		if e = shard.Close(); e != nil {
			return e
		}
		shard = nil
	}
	rawHash := hex.EncodeToString(hash.Sum(nil))
	if e = enrich.verify(rawHash, len(entries)); e != nil {
		return e
	}
	if len(entries) == 0 {
		return errors.New("empty pack")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].id < entries[j].id })
	for i := 1; i < len(entries); i++ {
		if entries[i].id == entries[i-1].id {
			return errors.New("duplicate stable feature ID")
		}
	}
	if e = writePackFile(tmp, "entries.bin", func(w *bufio.Writer) error {
		for _, a := range entries {
			if _, e := w.Write(a.encode()); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		return e
	}
	tiles := map[cell][]uint32{}
	var aliases []buildAlias
	knownCount := 0
	siteCount := 0
	for i, a := range entries {
		if a.site {
			siteCount++
		}
		x, y, X, Y := metroCells(a.box)
		if (X-x+1)*(Y-y+1) > 256 {
			tiles[largeTile] = append(tiles[largeTile], uint32(i))
		} else {
			for ix := x; ix <= X; ix++ {
				for iy := y; iy <= Y; iy++ {
					c := cell{ix, iy}
					tiles[c] = append(tiles[c], uint32(i))
				}
			}
		}
		for _, k := range a.labels {
			aliases = append(aliases, buildAlias{k, uint32(i)})
		}
	}
	keys := make([]cell, 0, len(tiles))
	for k := range tiles {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return cellLess(keys[i], keys[j]) })
	if e = writePackFile(tmp, "tiles.bin", func(w *bufio.Writer) error {
		var off uint64
		for _, c := range keys {
			var b [diskTileBytes]byte
			binary.BigEndian.PutUint32(b[:4], uint32(int32(c.x)))
			binary.BigEndian.PutUint32(b[4:8], uint32(int32(c.y)))
			binary.BigEndian.PutUint64(b[8:16], off)
			binary.BigEndian.PutUint32(b[16:], uint32(len(tiles[c])))
			if _, e := w.Write(b[:]); e != nil {
				return e
			}
			off += uint64(len(tiles[c])) * 4
		}
		return nil
	}); e != nil {
		return e
	}
	if e = writePackFile(tmp, "postings.bin", func(w *bufio.Writer) error {
		for _, c := range keys {
			for _, x := range tiles[c] {
				if e := writeUint32(w, x); e != nil {
					return e
				}
			}
		}
		return nil
	}); e != nil {
		return e
	}
	sort.Slice(aliases, func(i, j int) bool {
		if aliases[i].k == aliases[j].k {
			return aliases[i].ord < aliases[j].ord
		}
		return aliases[i].k < aliases[j].k
	})
	// Ambiguous labels never resolve to arbitrary buildings.
	unique := aliases[:0]
	for i := 0; i < len(aliases); {
		j := i + 1
		for j < len(aliases) && aliases[j].k == aliases[i].k {
			j++
		}
		if aliases[i].ord == aliases[j-1].ord {
			unique = append(unique, aliases[i])
		}
		i = j
	}
	if e = writePackFile(tmp, "aliases.bin", func(w *bufio.Writer) error {
		var off uint64
		for _, a := range unique {
			var b [diskAliasBytes]byte
			binary.BigEndian.PutUint64(b[:8], off)
			binary.BigEndian.PutUint32(b[8:12], uint32(len(a.k)))
			binary.BigEndian.PutUint32(b[12:16], a.ord)
			if _, e := w.Write(b[:]); e != nil {
				return e
			}
			off += uint64(len(a.k))
		}
		return nil
	}); e != nil {
		return e
	}
	if e = writePackFile(tmp, "alias-data.bin", func(w *bufio.Writer) error {
		for _, a := range unique {
			if _, e := w.WriteString(a.k); e != nil {
				return e
			}
		}
		return nil
	}); e != nil {
		return e
	}
	if e = writePackFile(tmp, "known.bin", func(w *bufio.Writer) error {
		for i, a := range entries {
			if a.known {
				knownCount++
				if e := writeUint32(w, uint32(i)); e != nil {
					return e
				}
			}
		}
		return nil
	}); e != nil {
		return e
	}
	if o.Mytishchi {
		city.Coverage = mytishchiCoverage
	}
	manifest := packManifest{Version: 1, City: o.City, Snapshot: o.Snapshot, Coverage: city.Coverage, Count: len(entries), KnownCount: knownCount, SiteCount: siteCount, Shards: shards, FootprintsSHA256: rawHash, Files: map[string]packFile{}}
	files, e := os.ReadDir(tmp)
	if e != nil {
		return e
	}
	for _, f := range files {
		d, e := fileDigest(filepath.Join(tmp, f.Name()))
		if e != nil {
			return e
		}
		manifest.Files[f.Name()] = d
	}
	data, e := json.MarshalIndent(manifest, "", "  ")
	if e != nil {
		return e
	}
	if e = os.WriteFile(filepath.Join(tmp, "manifest.json"), data, 0644); e != nil {
		return e
	}
	if e = os.Chmod(tmp, 0755); e != nil {
		return e
	}
	return os.Rename(tmp, target)
}
