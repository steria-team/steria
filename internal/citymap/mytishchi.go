package citymap

import (
	"errors"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Mytishchi is a separate, optional disk pack within the Moscow catalogue.
// Keep the base manifest and footprint fingerprint byte-identical so the
// existing Moscow registry, monument and photo sidecars remain pinned.
const mytishchiCoverage = "Город Мытищи (OSM relation 376977), Московская область"

func openMytishchiExtension(dir string, base *diskCity) (*diskCity, Bounds, error) {
	ext, err := openDiskCity(filepath.Join(dir, "mytishchi"), "msk", mytishchiCoverage)
	if err != nil {
		return nil, Bounds{}, err
	}
	fail := func() (*diskCity, Bounds, error) {
		ext.close()
		return nil, Bounds{}, errors.New("invalid or overlapping Mytishchi extension")
	}
	var bounds Bounds
	prev := ""
	// Validate every extension ordinal against the existing base index.
	// No per-house data or index is retained in heap at startup.
	for i := 0; i < ext.manifest.Count; i++ {
		e, ok := ext.entry(i)
		if !ok || !e.box.Valid() || e.id <= prev || base.hasIDLocal(e.id) {
			return fail()
		}
		prev = e.id
		if i == 0 {
			bounds = e.box
		} else {
			bounds = Bounds{min(bounds[0], e.box[0]), min(bounds[1], e.box[1]), max(bounds[2], e.box[2]), max(bounds[3], e.box[3])}
		}
	}
	ext.isMytishchi = true
	return ext, bounds, nil
}
func mytishchiQualified(s string) bool {
	q := searchKey(s)
	return q == "мытищи" || strings.HasPrefix(q, "мытищи ") || strings.HasPrefix(q, "мытищи,")
}

func mytishchiQuery(s string) string {
	q := searchKey(s)
	rest := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(strings.TrimPrefix(q, "мытищи")), ","))
	if rest == "" {
		return "мытищи"
	}
	return "мытищи, " + rest
}

// Building start_date and above-ground building:levels are source statements
// about this OSM footprint, not independently verified historic facts. Keep
// only unambiguous four-digit years and positive integer floor counts; do not
// turn a timestamp, period, reconstruction marker, range or lifecycle into a year.
func attachMytishchiOSMTags(f *Feature, snapshot string) {
	tags := f.Properties.OSMTags
	building := tags["building"]
	switch building {
	case "", "no", "construction", "demolished", "ruins", "proposed", "abandoned":
		return
	}
	if f.Properties.Reported == nil {
		f.Properties.Reported = map[string]Fact{}
	}
	src := Source{URL: f.Properties.SourceURL, Title: "OpenStreetMap", SourceID: strings.TrimPrefix(f.ID, "msk-osm-"), License: "ODbL-1.0", LicenseURL: "https://opendatacommons.org/licenses/odbl/1-0/", Snapshot: snapshot, Match: "exact building footprint"}
	year := tags["start_date"]
	stamp, err := time.Parse(time.RFC3339, snapshot)
	if n, e := strconv.Atoi(year); err == nil && e == nil && len(year) == 4 && year == strconv.Itoa(n) && n >= 1500 && n <= stamp.Year() && n != 1917 {
		y := sourced(year, src, snapshot, "osm_building_start_date")
		y.Precision = "source_building_year"
		f.Properties.Reported["years"] = y
	}
	levels := tags["building:levels"]
	if n, e := strconv.Atoi(levels); e == nil && levels == strconv.Itoa(n) && n > 0 && n <= 150 {
		x := sourced(levels, src, snapshot, "osm_building_levels")
		x.Precision = "source_floor_count"
		f.Properties.Reported["floors"] = x
	}
}
