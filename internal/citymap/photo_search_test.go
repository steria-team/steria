package citymap

import (
	"context"
	"github.com/steria-team/steria/internal/houses"
	"os"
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
	if d, code, e := m.StartPhoto("msk", id, "owner", true); e != nil || code != 202 || d.PhotoStatus != "searching" {
		t.Fatal(d, code, e)
	}
	req := <-calls
	if req.ID != id || req.City != "msk" {
		t.Fatal(req)
	}
	// Capture the durable reservation before the blocked mock completes;
	// a new process must not replay or claim a published photo.
	crashDir := t.TempDir()
	raw, e := os.ReadFile(filepath.Join(journalDir, "research.json"))
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(filepath.Join(crashDir, "research.json"), raw, 0600); e != nil {
		t.Fatal(e)
	}
	crashed, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	if e = crashed.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if e = crashed.EnableFullResearch(crashDir, 1, 1, provider); e != nil {
		t.Fatal(e)
	}
	recovered, _ := crashed.Detail("msk", id)
	if recovered.PhotoStatus != "failed" || recovered.House.(houses.House).Photo != nil {
		t.Fatal(recovered)
	}
	if d, code, e := crashed.StartPhoto("msk", id, "owner", true); e != nil || code != 200 || d.PhotoStatus != "failed" {
		t.Fatal(d, code, e)
	}
	if len(calls) != 0 {
		t.Fatal("replayed interrupted owner photo")
	}
	crashed.Close()

	if _, code, _ := m.StartPhoto("msk", id, "owner", true); code != 202 {
		t.Fatal(code)
	}
	if d, code, _ := m.StartPhoto("bangkok", "bangkok-osm-way-4", "visitor", false); code != 403 || d.PhotoReason != "owner_photo_required" {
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

func TestPhotoFailureDiagnosticDurableAndNoRetryPolicyChange(t *testing.T) {
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 4)
	if err := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	journalDir := filepath.Join(dir, "research")
	calls := make(chan struct{}, 4)
	provider := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		calls <- struct{}{}
		return ResearchResult{PhotoAttempted: true}, NewPhotoFailure("commons_maxlag", 200)
	}
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(journalDir, 10, 10, provider); e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := open()
	id := "msk-osm-way-3"
	if d, status, e := m.StartPhoto("msk", id, "owner", true); status != 202 || e != nil {
		t.Fatal(d, status, e)
	}
	<-calls
	var last Detail
	deadline := time.Now().Add(3 * time.Second)
	for {
		last, _ = m.Detail("msk", id)
		if last.PhotoStatus == "failed" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(last)
		}
		time.Sleep(time.Millisecond)
	}
	if last.PhotoReason != "photo_search_failed" || last.PhotoFailureCode != "commons_maxlag" || last.PhotoFailureStatus != 200 || last.PhotoFailureAt == nil || last.PhotoRetryAt == nil || last.PhotoRetryAt.Sub(*last.PhotoFailureAt) != 10*time.Minute {
		t.Fatal(last)
	}
	if d, status, e := m.StartPhoto("msk", id, "owner", true); status != 200 || e != nil || d.PhotoFailureCode != "commons_maxlag" {
		t.Fatal(d, status, e)
	}
	m.Close()
	m = open()
	defer m.Close()
	d, _ := m.Detail("msk", id)
	if d.PhotoReason != last.PhotoReason || d.PhotoFailureCode != last.PhotoFailureCode || d.PhotoFailureStatus != 200 || d.PhotoFailureAt == nil || !d.PhotoFailureAt.Equal(*last.PhotoFailureAt) || len(calls) != 0 {
		t.Fatal(d)
	}
	if d2, status, e := m.StartPhoto("msk", id, "other-user", true); status != 200 || e != nil || d2.PhotoFailureCode != "commons_maxlag" || len(calls) != 0 {
		t.Fatal(d2, status, e)
	}
}

func TestPhotoFailureRejectsUnreviewedPersistedCode(t *testing.T) {
	d := Detail{}
	attachPhotoFailure(&d, record{PhotoFailureCode: "secret-raw-code", PhotoFailureStatus: 999, PhotoFailureAt: time.Now()})
	if d.PhotoFailureCode != "photo_search_other" || d.PhotoFailureStatus != 0 {
		t.Fatal(d)
	}
}

func TestCommonsSharedGateBlocksOtherCardsAndAutomaticReplay(t *testing.T) {
	dir := t.TempDir()
	src := writeMetroSynthetic(t, dir, "msk", 5)
	if err := BuildMetroPack(PackBuildOptions{City: "msk", Input: src, OutputDir: dir, Snapshot: "2026-12-26T00:00:00Z"}); err != nil {
		t.Fatal(err)
	}
	calls := make(chan ResearchRequest, 5)
	provider := func(ctx context.Context, req ResearchRequest, stage func(string)) (ResearchResult, error) {
		finish, b := req.CommonsGate.Acquire(ctx, req.PhotoOrigin == "manual")
		if b.Code != "" {
			return ResearchResult{}, b
		}
		calls <- req
		if req.ID == "msk-osm-way-3" {
			return ResearchResult{PhotoAttempted: true}, finish(PhotoFailure{Code: "commons_api_error", Status: 200, APICode: "other", Operation: "geosearch", Detail: "api_code"}, false)
		}
		finish(PhotoFailure{}, true)
		return ResearchResult{PhotoAttempted: true}, nil
	}
	open := func() *Map {
		m, e := Load("", nil)
		if e != nil {
			t.Fatal(e)
		}
		if e = m.EnableMetropolises(dir); e != nil {
			t.Fatal(e)
		}
		if e = m.EnableFullResearch(filepath.Join(dir, "research"), 10, 10, provider); e != nil {
			t.Fatal(e)
		}
		return m
	}
	m := open()
	if d, status, e := m.StartPhoto("msk", "msk-osm-way-3", "owner", true); status != 202 || e != nil {
		t.Fatal(d, status, e)
	}
	<-calls
	deadline := time.Now().Add(3 * time.Second)
	for {
		d, _ := m.Detail("msk", "msk-osm-way-3")
		if d.PhotoStatus == "failed" {
			if d.PhotoFailureStatus != 200 || d.PhotoFailureAPICode != "other" || d.PhotoAttemptCount != 1 || d.PhotoAttemptOrigin != "manual" || d.PhotoSearchAvailable == nil || *d.PhotoSearchAvailable {
				t.Fatal(d)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	m.Close()
	m = open()
	defer m.Close()
	d, _ := m.Detail("msk", "msk-osm-way-4")
	if d.PhotoSearchAvailable == nil || *d.PhotoSearchAvailable || d.AutoPhotoAvailable == nil || *d.AutoPhotoAvailable || d.PhotoReason != "commons_backoff" {
		t.Fatal(d)
	}
	if d, status, e := m.StartPhoto("msk", "msk-osm-way-4", "owner", true); status != 429 || e != nil || d.PhotoReason != "commons_backoff" || len(calls) != 0 {
		t.Fatal(d, status, e)
	}
	m.research.commons.now = func() time.Time { return time.Now().Add(20 * time.Minute) }
	d, _ = m.Detail("msk", "msk-osm-way-4")
	if d.PhotoSearchAvailable == nil || !*d.PhotoSearchAvailable || d.AutoPhotoAvailable == nil || *d.AutoPhotoAvailable {
		t.Fatal(d)
	}
	if d, status, e := m.StartPhoto("msk", "msk-osm-way-4", "owner", true); status != 202 || e != nil {
		t.Fatal(d, status, e)
	}
	<-calls
	deadline = time.Now().Add(3 * time.Second)
	for {
		d, _ := m.Detail("msk", "msk-osm-way-4")
		if d.PhotoStatus == "not_found" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal(d)
		}
		time.Sleep(time.Millisecond)
	}
	d, _ = m.Detail("msk", "msk-osm-way-3")
	if d.AutoPhotoAvailable == nil || *d.AutoPhotoAvailable || d.PhotoFailureAPICode != "other" || d.PhotoFailureStatus != 200 || len(calls) != 0 {
		t.Fatal(d)
	}
}
