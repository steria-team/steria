package httpapi

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type cardImageMock struct {
	fakeIllustrator
	g     *aiauto.Guard
	calls atomic.Int32
}

func (f *cardImageMock) AutomaticApproximateStatus(h houses.House) string {
	if h.Photo != nil {
		return "cached"
	}
	if h.AutoApproximateEligible {
		return "not_tried"
	}
	return "ineligible"
}
func (f *cardImageMock) StartAutomaticApproximate(h houses.House, user string, intent uint64) (pictures.Picture, error) {
	if !h.AutoApproximateEligible || user == "" {
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	if e := f.g.ReserveIntent(h.CityID, h.FeatureID, "image", aiauto.JobMilliRub, intent); e != nil {
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	if !f.g.CanDispatch(h.CityID, h.FeatureID, "image") {
		_ = f.g.Finish(h.CityID, h.FeatureID, "image", "failed")
		return pictures.Picture{Status: pictures.Failed}, nil
	}
	f.calls.Add(1)
	_ = f.g.Finish(h.CityID, h.FeatureID, "image", "completed")
	return pictures.Picture{Status: pictures.Ready}, nil
}
func TestCardEntryHTTPGenuineIntentAndCombinedOwnerOnly(t *testing.T) {
	testCardEntryHTTPGenuineIntentAndCombinedOwnerOnly(t, false)
}

func TestActivatedPrivateCardEntryDefaultOnlyDeliberateOpen(t *testing.T) {
	t.Setenv("OWNER_ONLY_EMERGENCY_OFF", "")
	testCardEntryHTTPGenuineIntentAndCombinedOwnerOnly(t, true)
}

func testCardEntryHTTPGenuineIntentAndCombinedOwnerOnly(t *testing.T, private bool) {
	dir := t.TempDir()
	raw := `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Polygon","coordinates":[[[100,9.5],[100.001,9.5],[100.001,9.501],[100,9.501],[100,9.5]]]},"properties":{"name":"Exact Pavilion","address":"22 Shore Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`
	if e := os.WriteFile(filepath.Join(dir, "samui.geojson"), []byte(raw), 0600); e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	g, e := aiauto.Open(dir, true, private)
	if e != nil {
		t.Fatal(e)
	}
	m.SetAutoAIGuard(g)
	var free, paid, photo atomic.Int32
	m.SetUnifiedFreeProvider(func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		free.Add(1)
		return citymap.ResearchResult{}, nil
	})
	if e = m.EnableFullResearch(dir, 10, 3, func(ctx context.Context, r citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		if !r.PhotoOnly || !r.ExplicitPhoto || r.AllowYandexPhotoDiscovery {
			t.Error("not free owner lookup", r)
		}
		photo.Add(1)
		return citymap.ResearchResult{PhotoAttempted: true}, nil
	}); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableUnifiedResearch(dir, 5, 100, 600000, true, func(ctx context.Context, r citymap.ResearchRequest, stage func(string)) (citymap.ResearchResult, error) {
		paid.Add(1)
		stage("searching_web")
		finish, e := citymap.ReserveUnifiedProviderCall(ctx, "direct_web", 488)
		if e != nil {
			return citymap.ResearchResult{}, e
		}
		if e = finish(citymap.UnifiedCallOutcome{HTTPStatus: 200}); e != nil {
			return citymap.ResearchResult{}, e
		}
		return citymap.ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	v, e := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	owner, visitor := visitorSession(t, v, "owner"), visitorSession(t, v, "visitor")
	fake := &cardImageMock{g: g}
	app := New(nil, fake, nil, nil, "", v, m)
	if private {
		app = NewOwnerOnlyDefault(nil, fake, nil, nil, "", v, m)
	}
	do := func(method, path, token, intent, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		if token != "" {
			r.Header.Set("Authorization", "Bearer "+token)
		}
		if intent != "" {
			r.Header.Set("X-Steria-Intent", intent)
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		return w
	}
	base := "/v1/building-research/samui-osm-way-1"
	get := base + "?city=samui&accuracy=expanded"
	entry := base + "/entry?city=samui&accuracy=expanded"
	budget := "/v1/admin/card-auto-budget"
	if w := do("GET", budget, visitor, "", ""); w.Code != 403 {
		t.Fatal(w.Code, w.Body)
	}
	if private {
		// The shipped initial preference and read-only status cause neither
		// reservation nor any mocked provider or free lookup.
		w := do("GET", budget, owner, "", "")
		var state aiauto.State
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &state) != nil || !state.Configured || !state.Enabled || !state.OwnerEnabled || state.ReservedMilliRub != 0 || free.Load() != 0 || paid.Load() != 0 || photo.Load() != 0 || fake.calls.Load() != 0 {
			t.Fatal(w.Code, w.Body)
		}
		if w = do("POST", entry, visitor, "card-open", ""); w.Code != 403 {
			t.Fatal(w.Code, w.Body)
		}
		if w = do("POST", entry, "", "card-open", ""); w.Code != 401 {
			t.Fatal(w.Code, w.Body)
		}
		if w = do("POST", budget+"/settings", owner, "explicit-setting", `{"enabled":false,"confirm":true}`); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	} else {
		if w := do("POST", budget+"/settings", owner, "explicit-setting", `{"enabled":true,"confirm":true}`); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}

	if w := do("GET", get, owner, "", ""); w.Code != 200 || free.Load() != 0 || paid.Load() != 0 || photo.Load() != 0 || fake.calls.Load() != 0 {
		t.Fatal(w.Code, w.Body)
	}
	if w := do("POST", entry, owner, "", ""); w.Code != 428 {
		t.Fatal(w.Code, w.Body)
	}
	caller := visitor
	if private {
		caller = owner
	}
	if w := do("POST", entry, caller, "card-open", ""); w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	wait := func(f func(citymap.UnifiedDetail) bool) {
		deadline := time.Now().Add(4 * time.Second)
		for time.Now().Before(deadline) {
			w := do("GET", get, owner, "", "")
			var d citymap.UnifiedDetail
			if w.Code == 200 && json.Unmarshal(w.Body.Bytes(), &d) == nil && f(d) {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatal("entry not terminal")
	}
	wait(func(d citymap.UnifiedDetail) bool { return d.FreeStatus == "not_found" })
	if paid.Load() != 0 || photo.Load() != 0 || fake.calls.Load() != 0 {
		t.Fatal("visitor or paused owner escalation")
	}
	if private {
		if w := do("POST", budget+"/settings", owner, "explicit-setting", `{"enabled":true,"confirm":true}`); w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		// Simulate status polling, accuracy switch, restore and enabled setting:
		// none is an admission. The already settled free attempt is read-only.
		for _, path := range []string{get, get, base + "?city=samui&accuracy=strict", get, budget} {
			if w := do("GET", path, owner, "", ""); w.Code != 200 {
				t.Fatal(w.Code, w.Body)
			}
		}
		if paid.Load() != 0 || photo.Load() != 0 || fake.calls.Load() != 0 || free.Load() != 1 {
			t.Fatal("read-only path dispatched after resume")
		}
		if s, e := g.Status(); e != nil || !s.Enabled || s.ReservedMilliRub != 0 {
			t.Fatal(s, e)
		}
	}
	w := do("POST", entry, owner, "card-open", "")
	if w.Code != 202 {
		t.Fatal(w.Code, w.Body)
	}
	wait(func(d citymap.UnifiedDetail) bool {
		return d.AutoImageStatus == "completed" && d.AutoStatus == "completed"
	})
	if paid.Load() != 1 || photo.Load() != 1 || fake.calls.Load() != 1 || free.Load() != 1 {
		t.Fatal(paid.Load(), photo.Load(), fake.calls.Load(), free.Load())
	}
	s, e := g.Status()
	if e != nil || s.ReservedMilliRub != 6000 || s.FactsCount != 1 || s.ImageCount != 1 {
		t.Fatal(s, e)
	}
	if w = do("POST", entry, owner, "card-open", ""); w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	if paid.Load() != 1 || photo.Load() != 1 || fake.calls.Load() != 1 {
		t.Fatal("reopen retried paid")
	}
}
