package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"path/filepath"
	"testing"
	"time"
)

func TestExplicitMetroPhotoDurabilityQuotaAndDedup(t *testing.T) {
	dir := t.TempDir()
	for _, city := range []string{"msk", "bangkok"} {
		src := writeMetroSynthetic(t, dir, city, 4)
		if err := BuildMetroPack(PackBuildOptions{City: city, Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); err != nil {
			t.Fatal(err)
		}
	}
	journalDir := filepath.Join(dir, "research")
	calls := make(chan ResearchRequest, 4)
	release := make(chan struct{})
	provider := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		if !req.PhotoOnly || !req.ExplicitPhoto || req.Scope != "building" {
			t.Error(req)
		}
		calls <- req
		<-release
		return ResearchResult{PhotoAttempted: true, Photo: &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/thumb/a/ab/Test.jpg/960px-Test.jpg", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg", Author: "Author", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: time.Now().UTC().Format(time.RFC3339), Lat: req.Lat, Lon: req.Lon}}, nil
	}
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(journalDir, 1, 1, provider); e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := open()
	id := "msk-osm-way-3"
	before, _ := m.Detail("msk", id)
	h := before.House.(houses.House)
	if before.PhotoSearchAvailable == nil || !*before.PhotoSearchAvailable || h.Photo != nil {
		t.Fatal(before)
	}
	if d, code, e := m.StartPhoto("msk", id, "visitor", false); e != nil || code != 202 || d.PhotoStatus != "searching" {
		t.Fatal(d, code, e)
	}
	req := <-calls
	if req.ID != id || req.City != "msk" {
		t.Fatal(req)
	}
	if _, code, _ := m.StartPhoto("msk", id, "another", false); code != 202 {
		t.Fatal(code)
	}
	if d, code, _ := m.StartPhoto("bangkok", "bangkok-osm-way-4", "visitor", false); code != 429 || d.PhotoReason != "daily_limit" {
		t.Fatal(code, d)
	}
	close(release)
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, _ := m.Detail("msk", id)
		if d.PhotoStatus == "ready" {
			if d.Status != before.Status || d.Info["name"].Value != before.Info["name"].Value || d.House.(houses.House).Photo == nil {
				t.Fatal(d)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if h2, ok := m.HouseByID(h.ID()); !ok || h2.Photo == nil || h2.FeatureID != id {
		t.Fatal(h2, ok)
	}
	if _, ok := m.HouseByID("bangkok-" + h.ID()[4:]); ok {
		t.Fatal("cross city")
	}
	if _, code, _ := m.StartPhoto("msk", id, "another", true); code != 200 {
		t.Fatal(code)
	}
	m.Close()
	m = open()
	defer m.Close()
	if h2, ok := m.HouseByID(h.ID()); !ok || h2.Photo == nil {
		t.Fatal(h2, ok)
	}
	if len(calls) != 0 {
		t.Fatal("replay or duplicate")
	}
	if m.Quota("visitor", false).Unlimited {
		t.Fatal("visitor unlimited")
	}
}

func TestReviewedPhotoFreshnessAndSubjectBinding(t *testing.T) {
	now := time.Date(2026, 12, 30, 0, 0, 0, 0, time.UTC)
	req := ResearchRequest{City: "msk", ID: "msk-osm-relation-3062892", Scope: "building", PhotoSourceURL: "https://www.openstreetmap.org/relation/3062892", PhotoSnapshot: "2026-12-29T00:11:00Z"}
	p := &LicensedPhoto{IdentityBasis: "reviewed_exact_subject", CoordinateKind: "building_subject", SubjectID: req.ID, CheckedAt: now.Format(time.RFC3339), License: "CC BY 4.0", Author: "Юрий Д.К.", SourceSHA1: "9eae542c8d58e828a7233a77f257536c3ca3a27c", Page: "https://commons.wikimedia.org/wiki/File:Moscow_Manege_-_2024.jpg", Source: "https://thumb.wikimedia.org/wikipedia/commons/thumb/7/7c/Moscow_Manege_-_2024.jpg/960px-Moscow_Manege_-_2024.jpg"}
	if !reviewedPhotoCurrent(req, p, now) {
		t.Fatal("fresh rejected")
	}
	if reviewedPhotoCurrent(req, p, now.Add(31*24*time.Hour)) {
		t.Fatal("stale accepted")
	}
	q := req
	q.ID = "other"
	if reviewedPhotoCurrent(q, p, now) {
		t.Fatal("wrong subject accepted")
	}
	q = req
	q.Scope = "site"
	if reviewedPhotoCurrent(q, p, now) {
		t.Fatal("site accepted")
	}
}
