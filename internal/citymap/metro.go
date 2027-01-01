package citymap

import (
	"encoding/binary"
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/steria-team/steria/internal/houses"
)

// EnableMetropolises loads only prebuilt, hash-validated packs. It never
// attempts to parse the Moscow raw GeoJSON on the serving process.
func (m *Map) EnableMetropolises(dir string) error {
	if strings.TrimSpace(dir) == "" {
		return errors.New("metropolis map data directory required")
	}
	if m.metro != nil {
		return errors.New("metropolis packs already initialized")
	}
	m.metro = map[string]*diskCity{}
	slots := make(chan struct{}, 3)
	var failures []error
	for _, id := range []string{"msk", "bangkok", NYCCityID} {
		if id == NYCCityID && os.Getenv("MAP_NYC_ENABLED") == "false" {
			continue
		}
		d, e := openDiskCity(dir, id)
		if os.IsNotExist(e) {
			continue
		}
		if e != nil {
			failures = append(failures, fmt.Errorf("%s pack: %w", id, e))
			continue
		}
		// Optional sidecar: missing/stale architect data degrades only that
		// read-only view, never the city's map or building cards.
		d.architects, e = loadArchitectIndex(dir, id, d.manifest.Count)
		if e != nil && !os.IsNotExist(e) {
			log.Print(architectIndexNotice(id, e))
		}
		if id == "msk" {
			d.photoCandidates, e = loadMskPhotoCandidates(dir, d.manifest)
			if e != nil && !os.IsNotExist(e) {
				log.Print("Moscow photo candidate index unavailable; ordinary photo search retained")
			}
		}
		c := metroCities[id]
		c.Footprints = true
		c.Snapshot = d.manifest.Snapshot
		c.BuildingCount = d.manifest.Count
		c.SiteCount = d.manifest.SiteCount
		if id == "msk" {
			extension, bounds, err := openMytishchiExtension(dir, d)
			if err == nil {
				d.mytishchi, d.mytishchiBounds = extension, bounds
				extension.slots = slots
				c.BuildingCount += extension.manifest.Count
				c.Coverage += "; город Мытищи (OSM relation 376977)"
				c.CoverageNote += " Мытищи: отдельный снимок " + extension.manifest.Snapshot + ", поиск сведений как в Москве, без поиска фото и рисунков."
			} else if !os.IsNotExist(err) {
				failures = append(failures, fmt.Errorf("Mytishchi pack: %w", err))
			}
		}
		d.slots = slots
		off := false
		c.ResearchEnabled = &off
		c.IllustrationEnabled = &off
		m.metro[id] = d
		m.cities = append(m.cities, c)
	}
	return errors.Join(failures...)
}
func (m *Map) CityAvailable(city string) bool {
	if !MetroCity(city) {
		return ValidCity(city)
	}
	return m != nil && m.metro[city] != nil
}
func metroDetail(city string, f *Feature, snapshot string) Detail {
	if f.metroSnapshot != "" {
		snapshot = f.metroSnapshot
	}
	d := Detail{ID: f.ID, City: city, DistrictID: f.Properties.DistrictID, Status: "metadata_only", Name: f.Properties.Name, Address: f.Properties.Address, Lat: f.center[1], Lon: f.center[0], Sources: []Source{}, Reason: "city_research_not_enabled", PhotoStatus: "not_tried", Info: map[string]Fact{}}
	// OSM canonical identity remains separate from historical source claims.
	osm := Source{URL: f.Properties.SourceURL, Title: "OpenStreetMap", SourceID: strings.Replace(strings.TrimPrefix(f.ID, city+"-osm-"), "-", "/", 1), License: "ODbL-1.0", LicenseURL: "https://opendatacommons.org/licenses/odbl/1-0/", Snapshot: snapshot}
	if city == NYCCityID {
		// Geometry OTI, name/addresses OTI or LPC: no fictitious OSM credit.
		d.Sources = append(d.Sources, nycSource(f.ID))
	} else {
		d.Sources = append(d.Sources, osm)
		for field, value := range map[string]string{"name": d.Name, "address": d.Address} {
			if value != "" {
				d.Info[field] = sourced(value, osm, snapshot, "source_dataset")
			}
		}
	}
	for field, fact := range f.Properties.Reported {
		// Preserve canonical name/address if provided by the geometry source.
		// Historical alternative is still separately exposed under imported_name/
		// imported_address, never silently replacing current map metadata.
		if _, exists := d.Info[field]; exists && (field == "name" || field == "address") {
			d.Info["imported_"+field] = fact
		} else {
			d.Info[field] = fact
		}
		already := false
		for _, s := range d.Sources {
			if s.URL == fact.Source.URL && s.SourceID == fact.Source.SourceID {
				already = true
				break
			}
		}
		if !already {
			d.Sources = append(d.Sources, fact.Source)
		}
	}
	if city == NYCCityID && f.Properties.HasInfo || city != NYCCityID && len(f.Properties.Reported) > 0 {
		d.Status = "known"
	}
	if len(d.Info) == 0 {
		d.Info = nil
	}
	d.SiteInfo = f.Properties.SiteReported
	d.SiteScope = f.Properties.SiteScope
	if len(d.SiteInfo) > 0 {
		d.SiteStatus = "partial"
		if f.Properties.SiteIdentity != nil {
			d.SiteSourceID = f.Properties.SiteIdentity.SourceID
		} else if name, ok := d.SiteInfo["name"]; ok {
			d.SiteSourceID = name.Source.SourceID
		}
	}
	h := houses.House{CityID: city, DistrictID: f.Properties.DistrictID, FeatureID: f.ID, Name: d.Name, Address: d.Address, Lat: &d.Lat, Lon: &d.Lon, ResearchInfo: d.Info, ResearchSources: d.Sources, SiteInfo: d.SiteInfo, SiteScope: d.SiteScope}
	if h.Name == "" {
		h.Name = d.Info["name"].Value
	}
	if h.Address == "" {
		h.Address = d.Info["address"].Value
	}
	field := func(key string) *string {
		if x, ok := d.Info[key]; ok && x.Value != "" {
			v := x.Value
			return &v
		}
		return nil
	}
	h.Architect, h.Style, h.Years = field("architect"), field("style"), field("years")
	if now, ok := d.Info["purpose"]; ok {
		h.Purpose = &houses.Purpose{Now: now.Value, AI: false, Sources: []string{now.Source.URL}}
	}
	if was, ok := d.Info["original_purpose"]; ok {
		if h.Purpose == nil {
			h.Purpose = &houses.Purpose{}
		}
		h.Purpose.Was = was.Value
		if !strings.Contains(strings.Join(h.Purpose.Sources, " "), was.Source.URL) {
			h.Purpose.Sources = append(h.Purpose.Sources, was.Source.URL)
		}
	}
	d.House = h
	return d
}
func (m *Map) metroFeed(city string, offset, limit int) ([]houses.House, int, *int) {
	out := []houses.House{}
	d := m.metro[city]
	if d == nil {
		return out, 0, nil
	}
	additional := m.additionalFeed(city)
	total := d.manifest.KnownCount + len(additional)
	if d.mytishchi != nil {
		total += d.mytishchi.manifest.KnownCount
	}
	offset = min(max(0, offset), total)
	end := min(offset+min(max(1, limit), 100), total)
	var buf [4]byte
	for i := offset; i < end; i++ {
		if i < len(additional) {
			if card, ok := m.Detail(city, additional[i].id); ok {
				if h, ok := card.House.(houses.House); ok {
					out = append(out, h)
				}
			}
			continue
		}
		pack, ordinal := d, i-len(additional)
		if ordinal >= d.manifest.KnownCount && d.mytishchi != nil {
			pack, ordinal = d.mytishchi, ordinal-d.manifest.KnownCount
		}
		if _, e := pack.known.ReadAt(buf[:], int64(ordinal)*4); e != nil {
			continue
		}
		if f, ok := pack.feature(int(binary.BigEndian.Uint32(buf[:]))); ok {
			if h, ok := m.canonicalDetail(m.attachPurpose(m.attachPhoto(m.attachMoscowResearch(metroDetail(city, f, pack.manifest.Snapshot))))).House.(houses.House); ok {
				out = append(out, h)
			}
		}
	}
	var next *int
	if end < total {
		next = &end
	}
	return out, total, next
}
