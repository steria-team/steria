package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestAutoPhotoSeparateBudgetNoDuplicateNoRetryAndRestart(t *testing.T) {
	t.Setenv("MAP_AUTO_PHOTO_ENABLED", "true")
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 5)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	calls := make(chan ResearchRequest, 4)
	release := make(chan struct{})
	fake := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		if !req.PhotoOnly || !req.ExplicitPhoto || req.PurposeOnly || req.Managed || req.Scope != "building" {
			t.Error(req)
		}
		calls <- req
		<-release
		if req.ID == "msk-osm-way-4" {
			return ResearchResult{PhotoAttempted: true}, nil
		}
		return ResearchResult{PhotoAttempted: true, Photo: &LicensedPhoto{Source: "https://upload.wikimedia.org/wikipedia/commons/a/ab/Test.jpg", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg", Author: "Author", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", CheckedAt: time.Now().UTC().Format(time.RFC3339), Lat: req.Lat, Lon: req.Lon}}, nil
	}
	var elapsed atomic.Int64
	base := time.Now().UTC()
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(filepath.Join(dir, "r"), 1, 1, fake); e != nil {
			t.Fatal(e)
		}
		m.research.now = func() time.Time { return base.Add(time.Duration(elapsed.Load())) }
		return m
	}
	m := open()
	id := "msk-osm-way-3"
	d, _ := m.Detail("msk", id)
	if d.AutoPhotoAvailable == nil || !*d.AutoPhotoAvailable || len(calls) != 0 {
		t.Fatal(d)
	}
	if _, code, _ := m.StartAutomaticPhoto("msk", id, ""); code != 401 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartAutomaticPhoto("msk", id, "user-a"); code != 202 {
		t.Fatal(code)
	}
	<-calls
	if _, code, _ := m.StartAutomaticPhoto("msk", id, "user-b"); code != 202 {
		t.Fatal(code)
	}
	if d, code, _ := m.StartAutomaticPhoto("msk", "msk-osm-way-4", "user-b"); code != 429 || d.PhotoReason != "auto_photo_limit" {
		t.Fatal(d, code)
	}
	close(release)
	wait := func(m *Map, id, status string) Detail {
		deadline := time.Now().Add(3 * time.Second)
		for {
			d, _ := m.Detail("msk", id)
			if d.PhotoStatus == status {
				return d
			}
			if time.Now().After(deadline) {
				t.Fatal(d)
			}
			time.Sleep(time.Millisecond)
		}
	}
	d = wait(m, id, "ready")
	if d.House.(houses.House).Photo == nil || d.AutoPhotoAvailable == nil || *d.AutoPhotoAvailable {
		t.Fatal(d)
	}
	q := m.Quota("user-a", false)
	if q.GlobalRemaining == nil || *q.GlobalRemaining != 1 || q.PersonalRemaining == nil || *q.PersonalRemaining != 1 {
		t.Fatal(q)
	}
	elapsed.Store(int64(3 * time.Second))
	if _, code, _ := m.StartAutomaticPhoto("msk", "msk-osm-way-4", "user-b"); code != 202 {
		t.Fatal(code)
	}
	<-calls
	miss := wait(m, "msk-osm-way-4", "not_found")
	if miss.AutoPhotoAvailable == nil || *miss.AutoPhotoAvailable || miss.PhotoRetryAt == nil {
		t.Fatal(miss)
	}
	elapsed.Store(int64(11 * time.Minute))
	if _, code, _ := m.StartAutomaticPhoto("msk", "msk-osm-way-4", "user-b"); code != 200 || len(calls) != 0 {
		t.Fatal(code)
	}
	d, _ = m.Detail("msk", "msk-osm-way-4")
	if d.PhotoSearchAvailable == nil || !*d.PhotoSearchAvailable {
		t.Fatal(d)
	}
	m.Close()
	m = open()
	defer m.Close()
	if _, code, _ := m.StartAutomaticPhoto("msk", id, "user-b"); code != 200 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartAutomaticPhoto("msk", "msk-osm-way-4", "user-a"); code != 200 || len(calls) != 0 {
		t.Fatal(code)
	}
	m.research.mu.Lock()
	if m.research.db.AutoPhotoTotal != 2 || m.research.db.AutoPhotoUsers["user-a"] != 1 || m.research.db.AutoPhotoUsers["user-b"] != 1 {
		t.Error(m.research.db.AutoPhotoTotal)
	}
	m.research.mu.Unlock()
	t.Setenv("MAP_AUTO_PHOTO_ENABLED", "false")
	if d, code, _ := m.StartAutomaticPhoto("msk", "msk-osm-way-5", "user-a"); code != 200 || *d.AutoPhotoAvailable || len(calls) != 0 {
		t.Fatal(d, code)
	}
}
