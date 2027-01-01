package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"sort"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/mediaaudit"
)

type inventoryManifest struct {
	root      *os.Root
	state     string
	records   []publicMediaRecord
	byBinding map[string]publicMediaRecord
}

func manifestBindingKey(variant, id, house string) string { return variant + "/" + id + "/" + house }
func readInventoryManifest(dir string) inventoryManifest {
	m := inventoryManifest{state: "not_configured"}
	if dir == "" {
		return m
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		m.state = "unavailable"
		return m
	}
	m.root = root
	m.state = "invalid_manifest"
	info, e := root.Lstat("manifest.json")
	if os.IsNotExist(e) {
		m.state = "missing_manifest"
		return m
	}
	if e != nil || !info.Mode().IsRegular() || info.Size() > publicManifestMaxBytes {
		return m
	}
	f, e := mediaaudit.OpenChild(root, "manifest.json")
	if e != nil {
		return m
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !current.Mode().IsRegular() || !os.SameFile(info, current) || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return m
	}
	b, e := io.ReadAll(io.LimitReader(f, publicManifestMaxBytes+1))
	after, statErr := root.Lstat("manifest.json")
	if e != nil || statErr != nil || !after.Mode().IsRegular() || !os.SameFile(info, after) || !after.ModTime().Equal(info.ModTime()) || after.Size() != info.Size() || len(b) > publicManifestMaxBytes || int64(len(b)) != info.Size() {
		return m
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	var parsed publicManifest
	if dec.Decode(&parsed) != nil || dec.Decode(new(any)) != io.EOF || parsed.Version != 1 || parsed.Records == nil {
		return m
	}
	if len(parsed.Records) > mediaaudit.MaxScan {
		m.state = "scan_limit"
		return m
	}
	route := map[string]publicMediaRecord{}
	byBinding := map[string]publicMediaRecord{}
	for _, r := range parsed.Records {
		if !validPublicMediaRecord(r) {
			return m
		}
		key := manifestBindingKey(r.Variant, r.ID, r.HouseID)
		if _, exists := byBinding[key]; exists {
			return m
		}
		routeKey := mediaRecordKey(r)
		if old, ok := route[routeKey]; ok && (old.SHA256 != r.SHA256 || old.Bytes != r.Bytes || old.ContentType != r.ContentType || old.SourcePage != r.SourcePage || old.Author != r.Author || old.License != r.License || old.LicenseURL != r.LicenseURL) {
			return m
		}
		route[routeKey] = r
		byBinding[key] = r
	}
	sort.Slice(parsed.Records, func(i, j int) bool {
		a, b := parsed.Records[i], parsed.Records[j]
		return manifestBindingKey(a.Variant, a.ID, a.HouseID) < manifestBindingKey(b.Variant, b.ID, b.HouseID)
	})
	m.state = "metadata_valid"
	m.records = parsed.Records
	m.byBinding = byBinding
	return m
}
func (m inventoryManifest) match(variant, id string, h houses.House, b mediaaudit.Bytes) string {
	if m.state != "metadata_valid" {
		return m.state
	}
	rec, ok := m.byBinding[manifestBindingKey(variant, id, h.ID())]
	if !ok {
		return "no_record"
	}
	if !publicMediaMatchesHouse(rec, h) {
		return "binding_or_credit_mismatch"
	}
	if b.State != "present" {
		return "bytes_unavailable"
	}
	if b.SHA256 != rec.SHA256 || b.Size != rec.Bytes || b.ContentType != rec.ContentType {
		return "hash_size_type_mismatch"
	}
	return "metadata_and_bytes_match"
}

// Compare configuration metadata to the already-loaded public manifest without
// opening another file, altering live state or claiming activation.
func (m inventoryManifest) matchesLoaded(active *publicMedia) bool {
	if active == nil || m.state != "metadata_valid" {
		return false
	}
	count := 0
	for _, entries := range active.byRoute {
		for _, entry := range entries {
			r := entry.record
			if other, ok := m.byBinding[manifestBindingKey(r.Variant, r.ID, r.HouseID)]; !ok || other != r {
				return false
			}
			count++
		}
	}
	return count == len(m.byBinding)
}
