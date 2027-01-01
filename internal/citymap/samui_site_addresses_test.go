package citymap

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"sync/atomic"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestSamuiSiteAddressesActual(t *testing.T) {
	for _, spool := range []bool{false, true} {
		name := "memory"
		if spool {
			name = "spool"
		}
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join("..", "..", "map-data")
			cache := ""
			if spool {
				cache = t.TempDir()
			}
			m, err := Load(dir, nil, cache)
			if err != nil {
				t.Fatal(err)
			}
			defer m.Close()
			if err := m.EnableOSMEnrichment(dir); err != nil {
				t.Fatal(err)
			}
			var calls atomic.Int32
			if err := m.EnableFullResearch(t.TempDir(), 20, 10, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
				calls.Add(1)
				return ResearchResult{}, nil
			}); err != nil {
				t.Fatal(err)
			}
			m.EnableManagedRetrieval(true)
			journalBefore, err := os.ReadFile(m.research.filename)
			if err != nil {
				t.Fatal(err)
			}
			if len(samuiSiteAddresses) != 13 {
				t.Fatal("unexpected reviewed count")
			}
			for id, entry := range samuiSiteAddresses {
				d, ok := m.Detail("samui", id)
				if !ok {
					t.Fatal("missing review contour", id)
				}
				fact := d.SiteInfo["address"]
				h := d.House.(houses.House)
				if fact.Value != entry.place+" · "+entry.address || fact.Source.SourceID != entry.gers ||
					fact.Confidence != "source_reported" || fact.IsVerified() || fact.Source.URL != samuiPlacesSourceURL ||
					fact.Source.Match != entry.match || fact.Precision != "associated_site_address" ||
					h.SiteInfo["address"].Value != fact.Value || h.Address != "" || d.Address != "" ||
					d.BuildingFacts["address"].Value != "" || h.BuildingFacts["address"].Value != "" ||
					d.Info["address"].Value != "" || d.SiteScope != "site" || h.SiteScope != "site" {
					t.Fatal(id, fact, h)
				}
				if _, ok := m.Lookup("samui", entry.address); ok {
					t.Fatal("new site address is a building lookup alias", id)
				}
				if req, _ := m.photoIdentity(d); req.Address == entry.address {
					t.Fatal("address is now an AI input", id)
				}
				e, ok := m.EnrichedDetail("samui", id)
				if !ok || !reflect.DeepEqual(e.SiteInfo, d.SiteInfo) {
					t.Fatal("different enrichment projection", id)
				}
			}
			for _, id := range []string{"samui-osm-way-1155734231", "samui-osm-way-528667745", "samui-osm-way-535549102", "samui-osm-way-532746216", "samui-osm-way-532746571", "samui-osm-way-545243774", "samui-osm-way-545243745", "samui-osm-way-1144600395", "samui-osm-way-533106787", samuiReviewedPagodaID} {
				d, ok := m.Detail("samui", id)
				if !ok || d.SiteInfo["address"].Value != "" {
					t.Fatal("rejected or unrelated contour got site address", id, d.SiteInfo)
				}
			}
			after, err := os.ReadFile(m.research.filename)
			if err != nil || calls.Load() != 0 || !reflect.DeepEqual(journalBefore, after) {
				t.Fatal("read-only source started work or mutated storage")
			}
		})
	}
}

func TestSamuiSiteAddressRejectsChangedEvidence(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	// A named contour is eligible only with no unique public POI; a new
	// ambiguous POI finding makes the old address association unsafe.
	const namedID = "samui-osm-way-1553637453"
	named, ok := m.detailWithSite("samui", namedID, false)
	if !ok || m.attachSamuiSiteAddress(named).SiteInfo["address"].Value == "" {
		t.Fatal("valid named contour did not project")
	}
	old, existed := m.osm.results[namedID]
	m.osm.results[namedID] = OSMIdentity{Decision: "rejected", Scope: "site", Reason: "ambiguous_poi"}
	if got := m.attachSamuiSiteAddress(named); got.SiteInfo["address"].Value != "" {
		t.Fatal("ambiguous named contour retained an address", got.SiteInfo)
	}
	if existed {
		m.osm.results[namedID] = old
	} else {
		delete(m.osm.results, namedID)
	}
	// OSMDetail's !present guard is defensive: its Samui Feature lookup
	// uses exactly the feature already required by attachSamuiSiteAddress.
	// A missing sidecar row is a present, rejected/no_unique_public_poi
	// result, tested for the named contour above; no corrupt map is forged.
	const id = "samui-osm-way-528664033"
	d, _ := m.detailWithSite("samui", id, false)
	if m.attachSamuiSiteAddress(d).SiteInfo["address"].Value == "" {
		t.Fatal("valid review did not project")
	}
	idx := m.indexes["samui"]
	f := idx.features[id]
	for _, tc := range []struct {
		name   string
		change func(*Detail) func()
	}{
		{"city", func(d *Detail) func() { d.City = "bangkok"; return func() {} }},
		{"address", func(d *Detail) func() { d.Address = "existing"; return func() {} }},
		{"raw address", func(d *Detail) func() {
			f.Properties.Address = "existing"
			return func() { f.Properties.Address = "" }
		}},
		{"missing sidecar", func(d *Detail) func() { old := m.osm; m.osm = nil; return func() { m.osm = old } }},
		{"snapshot", func(d *Detail) func() {
			old := m.osm.snapshot
			m.osm.snapshot = "2026-12-30T00:00:00Z"
			return func() { m.osm.snapshot = old }
		}},
		{"hash", func(d *Detail) func() {
			old := m.osm.footprintsSHA256
			m.osm.footprintsSHA256 = "other"
			return func() { m.osm.footprintsSHA256 = old }
		}},
		{"house", func(d *Detail) func() { d.House = nil; return func() {} }},
		{"house id", func(d *Detail) func() {
			h := d.House.(houses.House)
			h.FeatureID = "wrong"
			d.House = h
			return func() {}
		}},
		{"binding", func(d *Detail) func() {
			old := idx.samuiSiteAddressBindings[id]
			delete(idx.samuiSiteAddressBindings, id)
			return func() { idx.samuiSiteAddressBindings[id] = old }
		}},
		{"way version", func(d *Detail) func() {
			idx.samuiSiteAddressBindings[id].Version++
			return func() { idx.samuiSiteAddressBindings[id].Version-- }
		}},
		{"geometry", func(d *Detail) func() {
			old := f.Geometry.Coordinates
			f.Geometry.Coordinates = []byte("[]")
			return func() { f.Geometry.Coordinates = old }
		}},
		{"anchor", func(d *Detail) func() {
			old := m.osm.results[id]
			changed := old
			changed.SourceVersion++
			m.osm.results[id] = changed
			return func() { m.osm.results[id] = old }
		}},
		{"saved different site", func(d *Detail) func() {
			d.SiteInfo = map[string]Fact{"name": {Value: "A different place"}}
			return func() {}
		}},
		{"saved address", func(d *Detail) func() { d.SiteInfo = map[string]Fact{"address": {Value: "existing"}}; return func() {} }},
		{"source id", func(d *Detail) func() { d.SiteSourceID = "node/999"; return func() {} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c := d
			defer tc.change(&c)()
			got := m.attachSamuiSiteAddress(c)
			if got.SiteInfo["address"].Value != c.SiteInfo["address"].Value {
				t.Fatal("unexpected overlay", got.SiteInfo)
			}
		})
	}
}
