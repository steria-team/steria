package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestPublicAndOwnerSameStoredRecordAccuracy(t *testing.T) {
	dir, journal := t.TempDir(), t.TempDir()
	writeFixture(t, dir, "samui.geojson", `{"type":"FeatureCollection","features":[{"type":"Feature","id":"samui-osm-way-1","geometry":{"type":"Point","coordinates":[100,9.5]},"properties":{"name":"Fixture Pavilion","address":"23 Fixture Road","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/1"}}]}`)
	m, e := citymap.Load(dir, nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	fact := func(value, conf, path string) citymap.Fact {
		return citymap.Fact{Value: value, Confidence: conf, Source: citymap.Source{URL: "https://example.org/" + path, Title: "Public archive"}}
	}
	private := citymap.Fact{Value: "Hidden private note", Confidence: "ai_found", Source: citymap.Source{URL: "https://private.example/record"}}
	m.SetUnifiedFreeClaims(func(city, id string) map[string][]citymap.Fact {
		if city != "samui" || id != "samui-osm-way-1" {
			return nil
		}
		return map[string][]citymap.Fact{
			"years":            {fact("1920", "source_reported", "registered-year")},
			"style":            {fact("Modernism", "verified", "style"), fact("Other styling", "ai_found", "ai-style"), private},
			"architect":        {fact("Architect A", "verified", "a"), fact("Architect B", "verified", "b"), fact("Architect C", "ai_found", "c")},
			"purpose":          {fact("Library", "map_derived", "purpose")},
			"original_purpose": {fact("School", "ai_found", "old-purpose")},
			"floors":           {fact("5", "source_reported", "register-floors")},
			"series":           {fact("A-series", "verified", "register-series"), fact("B-series", "ai_found", "other-series")},
		}
	})
	var free, paid, network atomic.Int32
	m.SetUnifiedFreeProvider(func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		free.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected free provider")
	})
	if e = m.EnableUnifiedResearch(journal, 5, 100, 200000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		paid.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected paid provider")
	}); e != nil {
		t.Fatal(e)
	}
	s := localVisitors(t)
	owner, visitor := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	original := http.DefaultTransport
	http.DefaultTransport = publicTransport(func(*http.Request) (*http.Response, error) {
		network.Add(1)
		return nil, fmt.Errorf("forbidden network")
	})
	defer func() { http.DefaultTransport = original }()
	snapshot := func() map[string]string {
		out := map[string]string{}
		e := filepath.WalkDir(journal, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			b, e := os.ReadFile(p)
			if e != nil {
				return e
			}
			out[p] = fmt.Sprintf("%x", sha256.Sum256(b))
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	before := snapshot()
	app := newAPIMode(nil, nil, nil, nil, "", s, true, true, nil, m)
	path := "/v1/building-research/samui-osm-way-1?city=samui"
	var baseline citymap.UnifiedDetail
	for _, mode := range []string{"expanded", "strict", "balanced", "expanded", "strict"} {
		url := path + "&accuracy=" + mode
		ow := sessionRequest(app, "GET", url, owner)
		gw := request(app, "GET", url, "")
		vw := sessionRequest(app, "GET", url, visitor)
		if ow.Code != 200 || gw.Code != 200 || vw.Code != 200 || gw.Body.String() != vw.Body.String() {
			t.Fatal(mode, ow.Code, gw.Code, vw.Code)
		}
		admin := readAPIResponse[citymap.UnifiedDetail](t, ow, 200)
		guest := readAPIResponse[publicUnifiedDTO](t, gw, 200)
		if baseline.City == "" {
			baseline = admin
		}
		if admin.JobID != baseline.JobID || admin.FactsRevision != baseline.FactsRevision || admin.Status != baseline.Status || admin.SearchAvailable != baseline.SearchAvailable || admin.EntryAvailable != baseline.EntryAvailable || admin.FreeSearchAvailable != baseline.FreeSearchAvailable || admin.Quota != baseline.Quota || admin.Reason != baseline.Reason {
			t.Fatal("mode changed owner durable/admission state", mode)
		}
		if guest.SearchAvailable || guest.FreeSearchAvailable || guest.EntryAvailable || guest.Reason != "public_read_only" || strings.Contains(gw.Body.String(), "Hidden private note") || strings.Contains(gw.Body.String(), "private.example") || strings.Contains(gw.Body.String(), `"quota"`) {
			t.Fatal("guest unsafe", mode, gw.Body)
		}
		if guest.Accuracy != mode || admin.Accuracy != mode || !reflect.DeepEqual(guest.FilteredFields, admin.FilteredFields) {
			t.Fatal("different view semantics", mode, guest.FilteredFields, admin.FilteredFields)
		}
		switch mode {
		case "strict":
			for _, k := range []string{"years", "purpose", "original_purpose", "floors"} {
				a, g := admin.BuildingFacts[k], guest.BuildingFacts[k]
				if a.Confidence != "unknown" || g.Confidence != "unknown" || a.Value != "" || g.Value != "" || len(a.Sources) != 0 || len(g.Sources) != 0 || !containsPublicKey(guest.FilteredFields, k) {
					t.Fatal("strict leaked hidden base", k, a, g, guest.FilteredFields)
				}
			}
			for _, k := range []string{"style", "series"} {
				a, g := admin.BuildingFacts[k], guest.BuildingFacts[k]
				if a.Value == "" || a.Value != g.Value || a.Confidence != "verified" || g.Confidence != "verified" || a.Conflict || g.Conflict || len(a.Sources) != 1 || len(g.Sources) != 1 || g.Sources[0].Source.URL == "" {
					t.Fatal("verified evidence mismatch", k, a, g)
				}
			}
			a, g := admin.BuildingFacts["architect"], guest.BuildingFacts["architect"]
			if !a.Conflict || !g.Conflict || a.Value != "" || g.Value != "" || len(a.Sources) != 2 || len(g.Sources) != 2 {
				t.Fatal("verified disagreement mismatch", a, g)
			}
			for _, k := range []string{"name", "address"} {
				if admin.BuildingFacts[k].Value == "" || guest.BuildingFacts[k].Value != admin.BuildingFacts[k].Value {
					t.Fatal("navigation identity lost", k)
				}
			}
		case "expanded":
			for _, k := range []string{"years", "purpose", "original_purpose", "floors", "series", "style"} {
				a, g := admin.BuildingFacts[k], guest.BuildingFacts[k]
				if a.Value != g.Value || g.Value == "" || a.Confidence != g.Confidence || len(g.Sources) == 0 || g.Sources[0].Source.URL == "" {
					t.Fatal("public-safe accepted evidence lost", k, a, g)
				}
			}
			if !guest.BuildingFacts["style"].Conflict || !guest.BuildingFacts["architect"].Conflict || len(guest.FilteredFields) != 0 || !strings.Contains(ow.Body.String(), "Hidden private note") {
				t.Fatal("expanded conflict/private separation", guest)
			}
		}
	}
	// Direct guest mutation is still denied, even after selecting strict.
	for _, mode := range []string{"strict", "expanded"} {
		if w := request(app, "POST", path+"&accuracy="+mode, ""); w.Code != 401 {
			t.Fatal(w.Code)
		}
	}
	if network.Load() != 0 || paid.Load() != 0 || free.Load() != 0 || !reflect.DeepEqual(snapshot(), before) {
		t.Fatal("accuracy generated work or changed storage", network.Load(), paid.Load(), free.Load(), snapshot(), before)
	}
}
func TestPublicPrecisionExplicitUnknownRegisterWithoutFacts(t *testing.T) {
	p := publicUnifiedOf(citymap.UnifiedDetail{Accuracy: "strict", FilteredFields: []string{"floors", "series", "unsafe"}})
	if p.BuildingFacts["floors"].Confidence != "unknown" || p.BuildingFacts["series"].Confidence != "unknown" || len(p.FilteredFields) != 2 || strings.Contains(string(mustJSONForPrecision(t, p)), "unsafe") {
		t.Fatal(p)
	}
}
func mustJSONForPrecision(t *testing.T, v any) []byte {
	t.Helper()
	b, e := json.Marshal(v)
	if e != nil {
		t.Fatal(e)
	}
	return b
}
