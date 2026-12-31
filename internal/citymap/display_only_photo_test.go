package citymap

import (
	"context"
	"errors"
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestPhotoLicenseDoesNotMatter(t *testing.T) {
	for license, link := range map[string]string{
		"CC BY-SA 4.0":        "https://creativecommons.org/licenses/by-sa/4.0/",
		"GFDL":                "",
		"Лицензия не указана": "",
	} {
		p := LicensedPhoto{Source: "https://thumb.wikimedia.org/wikipedia/commons/thumb/a/ab/Test.jpg/960px-Test.jpg", Page: "https://commons.wikimedia.org/wiki/File:Test.jpg", License: license, LicenseURL: link, CheckedAt: time.Now().UTC().Format(time.RFC3339)}
		if !validLicensedPhoto(&p) {
			t.Fatal("refused", license)
		}
		h := houses.House{CityID: "msk", FeatureID: "test"}
		h.Photo = housePhotoFromLicensed(h, &p)
		if !h.CanGenerateIllustration() {
			t.Fatal("no drawing", license)
		}
		for _, bad := range []LicensedPhoto{
			{Source: "https://evil.example/a.jpg", Page: p.Page, CheckedAt: p.CheckedAt},
			{Source: p.Source, Page: p.Page, CheckedAt: p.CheckedAt, LicenseURL: "https://evil.example/"},
			{Source: p.Source, Page: p.Page, CheckedAt: p.CheckedAt, LicenseURL: "https://creativecommons.org/licenses/by-sa/4.0/?token=bad"},
		} {
			if validLicensedPhoto(&bad) {
				t.Fatal("untrusted address", bad)
			}
		}
	}
}

func TestYandexPhotoDiscoveryOnlyOwnerExplicitOnce(t *testing.T) {
	t.Setenv("MAP_YANDEX_PHOTO_DISCOVERY_ENABLED", "true")
	t.Setenv("MAP_AUTO_PHOTO_ENABLED", "true")
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 7)
	// Keep local fake geometry, pin three test IDs to the actual approved list.
	b, e := os.ReadFile(src)
	if e != nil {
		t.Fatal(e)
	}
	content := string(b)
	for from, to := range map[string]string{"msk-osm-way-3": "msk-osm-way-128945764", "msk-osm-way-4": "msk-osm-way-49494822", "msk-osm-way-5": "msk-osm-way-52475408", "msk-osm-way-7": "msk-osm-way-30858316"} {
		content = strings.ReplaceAll(content, `"`+from+`"`, `"`+to+`"`)
		content = strings.ReplaceAll(content, `"https://www.openstreetmap.org/way/`+strings.TrimPrefix(from, "msk-osm-way-")+`"`, `"https://www.openstreetmap.org/way/`+strings.TrimPrefix(to, "msk-osm-way-")+`"`)
	}
	if e = os.WriteFile(src, []byte(content), 0600); e != nil {
		t.Fatal(e)
	}
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	calls := make(chan ResearchRequest, 4)
	fake := func(_ context.Context, req ResearchRequest, _ func(string)) (ResearchResult, error) {
		calls <- req
		if req.ID == "msk-osm-way-30858316" {
			return ResearchResult{}, errors.New("provider busy")
		}
		return ResearchResult{PhotoAttempted: true}, nil
	}
	base := time.Now().UTC()
	var elapsed atomic.Int64
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(filepath.Join(dir, "research"), 10, 10, fake); e != nil {
			t.Fatal(e)
		}
		m.research.now = func() time.Time { return base.Add(time.Duration(elapsed.Load())) }
		return m
	}
	wait := func(m *Map, id string, wanted ...string) {
		status := "not_found"
		if len(wanted) > 0 {
			status = wanted[0]
		}
		deadline := time.Now().Add(3 * time.Second)
		for {
			d, _ := m.Detail("msk", id)
			if d.PhotoStatus == status {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal(d)
			}
			time.Sleep(time.Millisecond)
		}
	}
	m := open()
	id := "msk-osm-way-128945764"
	if _, code, _ := m.StartPhoto("msk", id, "owner", true); code != 202 {
		t.Fatal(code)
	}
	if q := <-calls; q.AllowYandexPhotoDiscovery || q.YandexPhotoReserved {
		t.Fatal("automatic paid", q)
	}
	wait(m, id)
	d, _ := m.Detail("msk", id)
	if d.YandexPhotoSearchAvailable == nil || !*d.YandexPhotoSearchAvailable || d.PhotoSearchAvailable == nil || *d.PhotoSearchAvailable {
		t.Fatal("distinct paid action unavailable", d)
	}
	if _, code, _ := m.StartYandexPhoto("msk", id, "owner", true); code != 202 {
		t.Fatal(code)
	}
	if q := <-calls; !q.AllowYandexPhotoDiscovery || !q.YandexPhotoSkipFree {
		t.Fatal("repeated free calls enabled", q)
	}
	wait(m, id)
	other := "msk-osm-way-49494822"
	if _, code, _ := m.StartPhoto("msk", other, "owner", true); code != 202 {
		t.Fatal(code)
	}
	if q := <-calls; q.AllowYandexPhotoDiscovery || q.YandexPhotoReserved {
		t.Fatal("visitor paid", q)
	}
	wait(m, other)
	ownerID := "msk-osm-way-52475408"
	if _, code, _ := m.StartYandexPhoto("msk", ownerID, "owner", true); code != 202 {
		t.Fatal(code)
	}
	if q := <-calls; !q.AllowYandexPhotoDiscovery || !q.YandexPhotoReserved {
		t.Fatal("explicit owner not reserved", q)
	}
	wait(m, ownerID)
	if _, code, _ := m.StartYandexPhoto("msk", "msk-osm-way-6", "owner", true); code != 403 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartPhoto("msk", "msk-osm-way-6", "owner", true); code != 202 {
		t.Fatal(code)
	}
	if q := <-calls; q.AllowYandexPhotoDiscovery || q.YandexPhotoReserved {
		t.Fatal("outside fixed pilot paid", q)
	}
	wait(m, "msk-osm-way-6")
	if _, code, _ := m.StartPhoto("msk", "msk-osm-way-30858316", "owner", true); code != 202 {
		t.Fatal(code)
	}
	if q := <-calls; q.AllowYandexPhotoDiscovery || q.YandexPhotoReserved {
		t.Fatal("ordinary owner button became paid", q)
	}
	wait(m, "msk-osm-way-30858316", "failed")
	if _, code, _ := m.StartYandexPhoto("msk", "msk-osm-way-30858316", "owner", true); code != 403 {
		t.Fatal("bypassed provider failure cooldown", code)
	}
	if !m.research.readKey(photoKey("msk", ownerID)).YandexPhotoAttempted || !m.research.db.MoscowPhotoReservations[photoKey("msk", ownerID)] {
		t.Fatal("reservation missing")
	}
	m.Close()
	elapsed.Store(int64(31 * 24 * time.Hour))
	m = open()
	defer m.Close()
	if _, code, _ := m.StartYandexPhoto("msk", ownerID, "owner", true); code != 403 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartPhoto("msk", ownerID, "owner", true); code != 202 {
		t.Fatal(code)
	}
	if q := <-calls; q.AllowYandexPhotoDiscovery || !q.YandexPhotoReserved {
		t.Fatal("charged again after restart", q)
	}
	wait(m, ownerID)
}
