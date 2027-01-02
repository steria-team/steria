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
	"github.com/steria-team/steria/internal/houses"
)

func TestSamuiOperatorSiteAddressesHTTP(t *testing.T) {
	t.Setenv("PUBLIC_READ_ONLY_ENABLED", "true")
	t.Setenv("PUBLIC_READ_ONLY_EMERGENCY_OFF", "")
	t.Setenv("OWNER_ONLY_EMERGENCY_OFF", "")
	dir := filepath.Join("..", "..", "map-data")
	journal := t.TempDir()
	m, e := citymap.Load(dir, nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	var free, paid, legacy, network atomic.Int32
	m.SetUnifiedFreeProvider(func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		free.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected free provider")
	})
	if e = m.EnableFullResearch(journal, 1, 1, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		legacy.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected legacy provider")
	}); e != nil {
		t.Fatal(e)
	}
	m.EnableManagedRetrieval(true)
	if e = m.EnableUnifiedResearch(journal, 5, 10, 200000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		paid.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected paid provider")
	}); e != nil {
		t.Fatal(e)
	}
	orig := http.DefaultTransport
	http.DefaultTransport = publicTransport(func(*http.Request) (*http.Response, error) {
		network.Add(1)
		return nil, fmt.Errorf("network forbidden")
	})
	defer func() { http.DefaultTransport = orig }()
	snapshot := func() map[string][32]byte {
		r := map[string][32]byte{}
		if err := filepath.WalkDir(journal, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			b, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			r[p] = sha256.Sum256(b)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		return r
	}
	before := snapshot()
	s := localVisitors(t)
	app := NewOwnerOnlyDefault(nil, nil, nil, nil, "", s, m)
	owner, guest := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	for _, tc := range []struct{ id, value, url, title, src, match string }{
		{"samui-osm-way-532746442", "Chaweng Bliss Bungalow · 17/37 Chaweng Beach, Koh Samui District, Surat Thani 84320", "https://www.chawengbliss.com/contact.php", "Chaweng Bliss Bungalow — официальный сайт", "chaweng-bliss-operator-contact", "operator_osm_poi_inside"},
		{"samui-osm-way-1232532293", "First Bungalow Beach Resort · 4/6 Moo 3 Chaweng Beach, Bophut, Koh Samui, Suratthani 84320 Thailand", "https://www.firstbungalowsamui.net/contact.html", "First Bungalow Beach Resort — официальный сайт", "first-bungalow-operator-contact", "operator_osm_named_footprint"},
		{"samui-osm-way-528060872", "Crystal Bay Beach Resort · 205 Moo 4, Had Thongtakian, Lamai, Amphoe Ko Samui, 84310", "https://crystalbaysamui.com/beachresort/about.php", "Crystal Bay Beach Resort — официальный сайт", "crystal-bay-operator-about", "operator_osm_poi_near"},
	} {
		var expected houses.ResearchFact
		for _, role := range []struct{ name, token string }{{"owner", owner}, {"guest", guest}} {
			for _, suffix := range []string{"", "&enrichment=1"} {
				r := sessionRequest(app, "GET", "/v1/feature/"+tc.id+"?city=samui"+suffix, role.token)
				var d citymap.Detail
				if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil {
					t.Fatal(tc.id, role.name, r.Code, r.Body)
				}
				f := d.SiteInfo["address"]
				if f.Value != tc.value || f.Source.URL != tc.url || f.Source.Title != tc.title || f.Source.SourceID != tc.src || f.Source.Match != tc.match ||
					f.Source.Snapshot != "2027-01-02" || f.Evidence != "reviewed_operator_site_address" || f.Confidence != "source_reported" ||
					f.Verified == nil || *f.Verified || f.Precision != "associated_site_address" || f.Source.License != "" || f.Source.LicenseURL != "" ||
					d.Address != "" || d.BuildingFacts["address"].Value != "" || d.BuildingFacts["years"].Value != "" || d.SiteScope != "site" {
					t.Fatal("operator HTTP contract", tc.id, role.name, r.Body)
				}
				b, _ := json.Marshal(d.House)
				var h houses.House
				if json.Unmarshal(b, &h) != nil || h.Address != "" || h.BuildingFacts["address"].Value != "" || h.BuildingFacts["years"].Value != "" || !reflect.DeepEqual(h.SiteInfo["address"], f) || h.SiteScope != "site" {
					t.Fatal(tc.id, role.name, string(b))
				}
				if expected.Value == "" {
					expected = f
				} else if !reflect.DeepEqual(expected, f) {
					t.Fatal("role/enrichment mismatch", tc.id, role.name, expected, f)
				}
				// Actual HTTP JSON for the separate UI contract reviewer.
				if suffix == "" {
					t.Logf("SAMUI_OPERATOR_CONTRACT %s %s %s", tc.id, role.name, r.Body.String())
				}
			}
			// Feature DTO carries raw display observations in both roles;
			// client filters site_info by accuracy. Unified API must never
			// promote this source to building address or a search target.
			for _, mode := range []string{"expanded", "balanced", "strict", "expanded"} {
				r := sessionRequest(app, "GET", "/v1/building-research/"+tc.id+"?city=samui&accuracy="+mode, role.token)
				var d citymap.UnifiedDetail
				if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil || d.Accuracy != mode || strings.Contains(r.Body.String(), tc.value) ||
					d.BuildingFacts["address"].Value != "" || d.BuildingFacts["years"].Value != "" || containsPublicKey(d.MissingFields, "address") || containsPublicKey(d.FoundFields, "address") {
					t.Fatal(tc.id, role.name, mode, r.Code, r.Body)
				}
				if role.name == "guest" && (d.SearchAvailable || d.EntryAvailable || d.FreeSearchAvailable) {
					t.Fatal("guest search opened", tc.id, mode)
				}
			}
		}
		if r := sessionRequest(app, "POST", "/v1/feature/"+tc.id+"/research?city=samui", guest); r.Code == 200 || r.Code == 202 {
			t.Fatal("guest mutation", tc.id, r.Code)
		}
	}
	if !reflect.DeepEqual(before, snapshot()) || free.Load() != 0 || paid.Load() != 0 || legacy.Load() != 0 || network.Load() != 0 {
		t.Fatal("GET initiated provider, network or durable write", free.Load(), paid.Load(), legacy.Load(), network.Load())
	}
}
