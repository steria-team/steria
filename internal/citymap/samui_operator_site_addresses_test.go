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

func TestSamuiOperatorSiteAddressesActual(t *testing.T) {
	if len(samuiSiteAddresses) != 13 || len(samuiOperatorSiteAddresses) != 3 {
		t.Fatal("wrong number of individually reviewed pins")
	}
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
			provider := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
				calls.Add(1)
				return ResearchResult{}, nil
			}
			if err := m.EnableFullResearch(t.TempDir(), 20, 10, provider); err != nil {
				t.Fatal(err)
			}
			m.EnableManagedRetrieval(true)
			m.SetUnifiedFreeProvider(provider)
			if err := m.EnableUnifiedResearch(t.TempDir(), 5, 10, 200000, true, provider); err != nil {
				t.Fatal(err)
			}
			j0, err := os.ReadFile(m.research.filename)
			if err != nil {
				t.Fatal(err)
			}
			u0, err := os.ReadFile(m.unified.filename)
			missing0 := os.IsNotExist(err)
			if err != nil && !missing0 {
				t.Fatal(err)
			}
			for id, entry := range samuiOperatorSiteAddresses {
				if _, old := samuiSiteAddresses[id]; old {
					t.Fatal("overlap with prior source", id)
				}
				d, ok := m.Detail("samui", id)
				if !ok {
					t.Fatal(id)
				}
				h := d.House.(houses.House)
				fact := d.SiteInfo["address"]
				if fact.Value != entry.place+" · "+entry.address || fact.Source.URL != entry.operatorURL ||
					fact.Source.Title != entry.operatorTitle || fact.Source.SourceID != entry.operatorSourceID ||
					fact.Source.Match != entry.match || fact.Source.Snapshot != "2027-01-02" ||
					fact.CheckedAt != "2027-01-02" || fact.Evidence != "reviewed_operator_site_address" ||
					fact.Precision != "associated_site_address" || fact.Confidence != "source_reported" ||
					fact.Verified == nil || *fact.Verified || fact.Source.License != "" || fact.Source.LicenseURL != "" ||
					!reflect.DeepEqual(h.SiteInfo["address"], fact) || d.SiteScope != "site" || h.SiteScope != "site" {
					t.Fatal(id, fact, h.SiteInfo)
				}
				if h.Address != "" || d.Address != "" || d.Info["address"].Value != "" || d.BuildingFacts["address"].Value != "" ||
					h.BuildingFacts["address"].Value != "" || d.BuildingFacts["years"].Value != "" || h.BuildingFacts["years"].Value != "" {
					t.Fatal("resort address became a physical building fact", id)
				}
				if _, ok := m.Lookup("samui", entry.address); ok {
					t.Fatal("site address became search alias", id)
				}
				if req, _ := m.photoIdentity(d); req.Address == entry.address {
					t.Fatal("site address became photo identity", id)
				}
				a, ok := m.OSMDetail("samui", id)
				if !ok || a.Decision != "accepted" || a.Scope != "site" || a.SourceID != entry.anchorID || a.SourceVersion != entry.anchorVersion || a.Reason != entry.anchorReason || a.Address != "" {
					t.Fatal("anchor changed", id, a)
				}
				other, ok := m.EnrichedDetail("samui", id)
				if !ok || !reflect.DeepEqual(other.SiteInfo, d.SiteInfo) {
					t.Fatal("inconsistent site information", id)
				}
				for _, mode := range []string{"expanded", "balanced", "strict"} {
					v, ok := m.UnifiedRead("samui", id, "test-owner", true, nil, nil)
					if !ok {
						t.Fatal("unified read unavailable", id)
					}
					v = ProjectUnifiedAccuracy(v, mode)
					if v.BuildingFacts["address"].Value != "" || v.BuildingFacts["years"].Value != "" || fieldIn(v.MissingFields, "address") || fieldIn(v.FoundFields, "address") {
						t.Fatal("site data entered canonical accuracy/search projection", id, mode, v)
					}
				}
				before, ok := m.detailWithSite("samui", id, false)
				if !ok {
					t.Fatal(id)
				}
				before = m.canonicalDetail(m.attachPurpose(m.attachPhoto(before)))
				after := m.attachSamuiSiteAddress(before)
				// Site addresses strictly append display-only fact; no other
				// changed building/paid/photo fields.
				bh, ah := before.House.(houses.House), after.House.(houses.House)
				ah.SiteInfo, ah.SiteScope = bh.SiteInfo, bh.SiteScope
				after.House = ah
				after.SiteInfo = before.SiteInfo
				after.SiteScope = before.SiteScope
				if !reflect.DeepEqual(before, after) {
					t.Fatal("non-site state changed", id)
				}
			}
			for _, id := range []string{"samui-osm-way-171490243", "samui-osm-way-727901806", "samui-osm-way-616109220", "samui-osm-way-616109221", "samui-osm-way-389860785", "samui-osm-way-528354670", "samui-osm-way-189993227"} {
				if _, ok := reviewedSamuiSiteAddress(id); ok {
					t.Fatal("unapproved candidate pinned", id)
				}
				d, ok := m.Detail("samui", id)
				if !ok || d.SiteInfo["address"].Value != "" {
					t.Fatal("unapproved site received imported address", id, d.SiteInfo)
				}
			}
			j1, err := os.ReadFile(m.research.filename)
			if err != nil {
				t.Fatal(err)
			}
			u1, err := os.ReadFile(m.unified.filename)
			missing1 := os.IsNotExist(err)
			if err != nil && !missing1 {
				t.Fatal(err)
			}
			if calls.Load() != 0 || !reflect.DeepEqual(j0, j1) || missing0 != missing1 || !reflect.DeepEqual(u0, u1) {
				t.Fatal("read mutated journals or invoked provider")
			}
		})
	}
}

func TestSamuiOperatorSiteAddressExactReasonAndPriority(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, err := Load(dir, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err = m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	for id, entry := range samuiOperatorSiteAddresses {
		d, ok := m.detailWithSite("samui", id, false)
		if !ok || m.attachSamuiSiteAddress(d).SiteInfo["address"].Value == "" {
			t.Fatal("valid exact operator pin rejected", id)
		}
		old := m.osm.results[id]
		for _, mutate := range []func(*OSMIdentity){
			func(a *OSMIdentity) { a.Reason = "other" }, func(a *OSMIdentity) { a.SourceID = "way/123" }, func(a *OSMIdentity) { a.SourceVersion++ },
			func(a *OSMIdentity) { a.Scope = "building" }, func(a *OSMIdentity) { a.Address = "existing" }, func(a *OSMIdentity) { a.Decision = "rejected" },
		} {
			changed := old
			mutate(&changed)
			m.osm.results[id] = changed
			if m.attachSamuiSiteAddress(d).SiteInfo["address"].Value != "" {
				t.Fatal("changed anchor admitted", id, entry.anchorReason, changed)
			}
		}
		m.osm.results[id] = old
		existing := d
		existing.SiteInfo = map[string]Fact{"address": {Value: "existing"}}
		if got := m.attachSamuiSiteAddress(existing); got.SiteInfo["address"].Value != "existing" {
			t.Fatal("overwrote saved address", id)
		}
	}
	const oldID = "samui-osm-way-528664033"
	old := samuiSiteAddresses[oldID]
	samuiOperatorSiteAddresses[oldID] = samuiOperatorSiteAddresses["samui-osm-way-532746442"]
	defer delete(samuiOperatorSiteAddresses, oldID)
	if got, ok := reviewedSamuiSiteAddress(oldID); !ok || got != old {
		t.Fatal("new wave overrode prior source")
	}
}
