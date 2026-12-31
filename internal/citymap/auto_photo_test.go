package citymap

import (
	"context"
	"path/filepath"
	"sync/atomic"
	"testing"
)

func TestAutoPhotoCardReadNeverPublishes(t *testing.T) {
	t.Setenv("MAP_AUTO_PHOTO_ENABLED", "true") // stale config must not bypass owner policy
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 5)
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	fake := func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		calls.Add(1)
		return ResearchResult{}, nil
	}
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
		return m
	}
	m := open()
	id := "msk-osm-way-3"
	for _, u := range []string{"visitor", "owner"} {
		d, code, e := m.StartAutomaticPhoto("msk", id, u)
		if e != nil || code != 200 || d.AutoPhotoAvailable == nil || *d.AutoPhotoAvailable || d.PhotoStatus != "not_tried" {
			t.Fatal(d, code, e)
		}
	}
	if _, code, _ := m.StartAutomaticPhoto("msk", id, ""); code != 401 {
		t.Fatal(code)
	}
	if d, code, _ := m.StartPhoto("msk", id, "visitor", false); code != 403 || d.PhotoReason != "owner_photo_required" {
		t.Fatal(d, code)
	}
	m.Close()
	m = open()
	defer m.Close()
	d, _ := m.Detail("msk", id)
	if d.AutoPhotoAvailable == nil || *d.AutoPhotoAvailable || d.PhotoStatus != "not_tried" || calls.Load() != 0 || m.research.db.AutoPhotoTotal != 0 {
		t.Fatal(d, calls.Load())
	}
}
