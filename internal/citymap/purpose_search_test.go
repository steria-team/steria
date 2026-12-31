package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"path/filepath"
	"testing"
	"time"
)

func TestPurposeSearchDurableSeparateAndQuota(t *testing.T) {
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 5)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	calls := make(chan ResearchRequest, 2)
	release := make(chan struct{})
	provider := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		if !req.PurposeOnly || req.PhotoOnly || req.Scope != "building" {
			t.Error(req)
		}
		calls <- req
		stage("checking_sources")
		<-release
		return ResearchResult{Facts: map[string]Fact{"purpose": Fact{Value: "Музей", Source: Source{URL: "https://en.wikipedia.org/wiki/Building"}}.WithProvenance(true), "original_purpose": Fact{Value: "Почта", Source: Source{URL: "https://en.wikipedia.org/wiki/Building"}}.WithProvenance(true), "architect": Fact{Value: "Ignored", Source: Source{URL: "https://en.wikipedia.org/wiki/Building"}}.WithProvenance(true)}}, nil
	}
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(filepath.Join(dir, "r"), 1, 1, provider); e != nil {
			t.Fatal(e)
		}
		m.EnablePurposeSearch()
		return m
	}
	m := open()
	id := "msk-osm-way-3"
	before, _ := m.Detail("msk", id)
	if before.PurposeSearchAvailable == nil || !*before.PurposeSearchAvailable {
		t.Fatal(before)
	}
	if len(calls) != 0 {
		t.Fatal("GET started work")
	}
	if d, code, e := m.StartPurpose("msk", id, "u", false); e != nil || code != 202 || d.PurposeStatus != "searching" {
		t.Fatal(d, code, e)
	}
	<-calls
	if _, code, _ := m.StartPurpose("msk", id, "other", false); code != 202 {
		t.Fatal(code)
	}
	if d, code, _ := m.StartPhoto("msk", id, "owner", true); code != 429 || d.PhotoReason != "busy" {
		t.Fatal(code, d)
	}
	if _, code, _ := m.StartPurpose("msk", "msk-osm-way-4", "u", false); code != 429 {
		t.Fatal(code)
	}
	close(release)
	wait := func(m *Map) {
		deadline := time.Now().Add(2 * time.Second)
		for {
			d, _ := m.Detail("msk", id)
			if d.PurposeStatus == "ready" {
				h := d.House.(houses.House)
				if h.Purpose.Now != "Музей" || h.Purpose.Was != "Почта" || h.Architect != nil || !h.ResearchInfo["purpose"].IsVerified() || d.Status != before.Status || h.Photo != nil {
					t.Fatal(d)
				}
				return
			}
			if time.Now().After(deadline) {
				t.Fatal(d)
			}
			time.Sleep(time.Millisecond)
		}
	}
	wait(m)
	cards, total, _ := m.HouseFeed("msk", 0, 20)
	if total != 1 || len(cards) != 1 || cards[0].FeatureID != id || cards[0].BuildingFacts["purpose"].Value != "Музей" {
		t.Fatal(total, cards)
	}
	m.Close()
	m = open()
	defer m.Close()
	wait(m)
	if _, code, _ := m.StartPurpose("msk", id, "owner", true); code != 200 {
		t.Fatal(code)
	}
	if len(calls) != 0 {
		t.Fatal("duplicate/replay")
	}
}
