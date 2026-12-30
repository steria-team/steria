package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMoscowResearchSeparatePilotDurabilityAndSharedFacts(t *testing.T) {
	t.Setenv("MAP_YANDEX_PHOTO_DISCOVERY_ENABLED", "true")
	dir := t.TempDir()
	src := filepath.Join(dir, "msk.geojson")
	raw := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"msk-osm-way-128945764","geometry":{"type":"Point","coordinates":[37.61,55.75]},"properties":{"name":"Example Building","address":"Тверская улица 10","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/128945764"}},{"type":"Feature","id":"msk-osm-way-49494822","geometry":{"type":"Point","coordinates":[37.62,55.75]},"properties":{"name":"A","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/49494822"}},{"type":"Feature","id":"msk-osm-way-52475408","geometry":{"type":"Point","coordinates":[37.63,55.75]},"properties":{"name":"Other Building","address":"Арбат 12","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/52475408"}}]}`
	if e := os.WriteFile(src, []byte(raw), 0600); e != nil {
		t.Fatal(e)
	}
	if e := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); e != nil {
		t.Fatal(e)
	}
	calls := make(chan ResearchRequest, 2)
	release := make(chan struct{})
	fake := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		if req.PhotoOnly {
			calls <- req
			return ResearchResult{PhotoAttempted: true}, nil
		}
		if req.City != "msk" || !req.Managed || req.Accuracy != "strict" || !req.SkipPhoto || req.Scope != "building" {
			t.Error(req)
		}
		calls <- req
		stage("searching_web")
		<-release
		return ResearchResult{Facts: map[string]Fact{"years": Fact{Value: "1900", Source: Source{URL: "https://ru.wikipedia.org/wiki/Пример"}, CheckedAt: "2026-12-30T00:00:00Z"}.WithProvenance(true), "original_purpose": Fact{Value: "Почта", Source: Source{URL: "https://ru.wikipedia.org/wiki/Пример"}}.WithProvenance(true)}}, nil
	}
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(filepath.Join(dir, "r"), 3, 1, fake); e != nil {
			t.Fatal(e)
		}
		m.ConfigureManagedRetrievalPilot(true, 10)
		m.EnablePurposeSearch()
		m.ConfigureMoscowResearch(true, 1)
		return m
	}
	m := open()
	id := "msk-osm-way-128945764"
	d, _ := m.Detail("msk", id)
	if d.PurposeSearchAvailable != nil && *d.PurposeSearchAvailable {
		t.Fatal("separate paid purpose bypass", d)
	}
	if _, code, _ := m.StartPurpose("msk", id, "owner", true); code != 503 {
		t.Fatal(code)
	}
	if !d.ManagedRefreshAvailable || len(calls) != 0 {
		t.Fatal(d)
	}
	if _, code, _ := m.StartAlgorithmAccuracy(context.Background(), "msk", id, "visitor", false, "managed", "strict"); code != 403 {
		t.Fatal(code)
	}
	if d, code, _ := m.StartAlgorithmAccuracy(context.Background(), "msk", "msk-osm-way-49494822", "owner", true, "managed", "strict"); code != 200 || d.Reason != "unidentified_building" {
		t.Fatal(d, code)
	}
	if d, code, e := m.StartAlgorithmAccuracy(context.Background(), "msk", id, "owner", true, "managed", "strict"); e != nil || code != 202 || d.Status != "researching" {
		t.Fatal(d, code, e)
	}
	req := <-calls
	if req.Address != "Тверская улица 10" {
		t.Fatal(req)
	}
	if _, code, _ := m.StartAlgorithmAccuracy(context.Background(), "msk", id, "owner", true, "managed", "strict"); code != 202 {
		t.Fatal(code)
	}
	if _, code, _ := m.StartYandexPhoto("msk", id, "owner", true); code != 429 {
		t.Fatal("parallel paid operation not blocked", code)
	}
	q := m.Quota("owner", true)
	if q.PilotRemaining == nil || *q.PilotRemaining != 10 || q.MoscowPilotRemaining == nil || *q.MoscowPilotRemaining != 0 || q.MoscowPilotReservedMilliRub == nil || *q.MoscowPilotReservedMilliRub != 3000 {
		t.Fatal(q)
	}
	if d, code, _ := m.StartAlgorithmAccuracy(context.Background(), "msk", "msk-osm-way-52475408", "owner", true, "managed", "strict"); code != 429 || d.Reason != "moscow_pilot_limit" {
		t.Fatal(d, code)
	}
	close(release)
	wait := func(m *Map) {
		deadline := time.Now().Add(3 * time.Second)
		for {
			d, _ := m.Detail("msk", id)
			if d.Status == "partial" {
				h := d.House.(houses.House)
				if h.BuildingFacts["years"].Value != "1900" || h.BuildingFacts["original_purpose"].Value != "Почта" || h.Photo != nil {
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
	if _, code, _ := m.StartYandexPhoto("msk", id, "owner", true); code != 202 {
		t.Fatal("shared photo reservation missing", code)
	}
	photoReq := <-calls
	if !photoReq.PhotoOnly || !photoReq.AllowYandexPhotoDiscovery || photoReq.ID != id {
		t.Fatal(photoReq)
	}
	for deadline := time.Now().Add(3 * time.Second); ; {
		d, _ := m.Detail("msk", id)
		if d.PhotoStatus == "not_found" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	if q := m.Quota("owner", true); q.MoscowPilotReservedMilliRub == nil || *q.MoscowPilotReservedMilliRub != 4000 {
		t.Fatal(q)
	}
	m.Close()
	m = open()
	defer m.Close()
	wait(m)
	if q := m.Quota("owner", true); q.MoscowPilotReservedMilliRub == nil || *q.MoscowPilotReservedMilliRub != 4000 {
		t.Fatal(q)
	}
	if _, code, _ := m.StartYandexPhoto("msk", id, "owner", true); code != 403 {
		t.Fatal("photo repeated after restart", code)
	}
	if _, code, _ := m.StartAlgorithmAccuracy(context.Background(), "msk", id, "owner", true, "managed", "strict"); code != 200 || len(calls) != 0 {
		t.Fatal(code)
	}
	cards, total, _ := m.HouseFeed("msk", 0, 20)
	if total != 1 || len(cards) != 1 || cards[0].FeatureID != id {
		t.Fatal(total, cards)
	}
	m.ConfigureMoscowResearch(false, 0)
	d, _ = m.Detail("msk", id)
	if d.BuildingFacts["years"].Value != "1900" || d.ManagedRefreshAvailable || d.PurposeSearchAvailable != nil && *d.PurposeSearchAvailable {
		t.Fatal(d)
	}
	if _, code, _ := m.StartPurpose("msk", id, "owner", true); code != 503 {
		t.Fatal("photo-only pilot allowed paid purpose bypass", code)
	}
	t.Setenv("MAP_YANDEX_PHOTO_DISCOVERY_ENABLED", "false")
	d, _ = m.Detail("msk", id)
	if d.PurposeSearchAvailable == nil || !*d.PurposeSearchAvailable {
		t.Fatal("legacy purpose not restored after both pilot flags disabled", d)
	}
}

func TestActualMoscowFixedPilotEligibilityReadOnly(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual packs not supplied")
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableFullResearch(t.TempDir(), 20, 3, func(context.Context, ResearchRequest, func(string)) (ResearchResult, error) {
		t.Fatal("GET must not start paid lookup")
		return ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	m.ConfigureMoscowResearch(true, 10)
	ids := []string{"msk-osm-way-128945764", "msk-osm-way-49494822", "msk-osm-way-52475408", "msk-osm-way-30858316", "msk-osm-way-28825334", "msk-osm-way-242682019", "msk-osm-way-373408377", "msk-osm-relation-7418774", "msk-osm-way-31543864", "msk-osm-way-486209100"}
	eligible := 0
	for _, id := range ids {
		d, ok := m.Detail("msk", id)
		if !ok {
			t.Fatal("missing approved actual ID", id)
		}
		if d.ManagedRefreshAvailable {
			eligible++
		}
		t.Log(id, d.Name, d.Address, "eligible", d.ManagedRefreshAvailable, d.Reason)
	}
	if eligible != 10 {
		t.Fatal("not all eligible approved cards", eligible)
	}
	t.Logf("%d/%d fixed actual cards eligible on exact address; no paid calls", eligible, len(ids))
	if q := m.Quota("owner", true); q.MoscowPilotRemaining == nil || *q.MoscowPilotRemaining != 10 || q.MoscowPilotReservedMilliRub == nil || *q.MoscowPilotReservedMilliRub != 0 {
		t.Fatal(q)
	}
}

func TestMoscowSharedPilotMonetaryCeiling(t *testing.T) {
	r := &Research{db: journal{MoscowReservations: map[string]bool{}, MoscowPhotoReservations: map[string]bool{}}}
	ids := []string{"msk-osm-way-128945764", "msk-osm-way-49494822", "msk-osm-way-52475408", "msk-osm-way-30858316", "msk-osm-way-28825334", "msk-osm-way-242682019", "msk-osm-way-373408377", "msk-osm-relation-7418774", "msk-osm-way-31543864", "msk-osm-way-486209100"}
	for _, id := range ids {
		if !moscowPilotAllowed(id) {
			t.Fatal(id)
		}
		r.db.MoscowReservations[key("msk", id)] = true
		r.db.MoscowPhotoReservations[photoKey("msk", id)] = true
	}
	if moscowPilotAllowed("msk-osm-way-1") || r.moscowReservedMilliRub() != moscowTotalReserveMilliRub || r.moscowReservedMilliRub()+moscowPhotoReserveMilliRub <= moscowTotalReserveMilliRub {
		t.Fatal(r.moscowReservedMilliRub())
	}
}
