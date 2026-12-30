package httpapi

import (
	"encoding/json"
	"os"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestActualMetroCanonicalKeepsBuildingSourceFacts(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual packs not supplied")
	}
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	app := New(nil, nil, nil, nil, "", nil, m)
	gpo := request(app, "GET", "/v1/feature/bangkok-osm-way-231293478?city=bangkok", "")
	var d struct {
		BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
		House         houses.House                   `json:"house"`
	}
	if gpo.Code != 200 || json.Unmarshal(gpo.Body.Bytes(), &d) != nil {
		t.Fatal(gpo.Code, gpo.Body)
	}
	for field, want := range map[string]string{"years": "1935–1939", "original_purpose": "Post and telegraph headquarters"} {
		f := d.BuildingFacts[field]
		if f.Value != want || f.Confidence != "source_reported" || len(f.Sources) == 0 || f.Sources[0].Source.URL != d.House.ResearchInfo[field].Source.URL || f.CheckedAt == "" {
			t.Fatal(field, f, d.House.ResearchInfo[field])
		}
	}
	if f := d.BuildingFacts["address"]; f.Value == "" || f.Confidence != "map_derived" || f.CheckedAt != "2026-12-26T00:00:00Z" {
		t.Fatal("address snapshot", f)
	}
	for _, city := range []string{"bangkok", "msk"} {
		r := request(app, "GET", "/v1/city/houses?city="+city+"&limit=100", "")
		var result struct {
			Houses []houses.House `json:"houses"`
		}
		if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &result) != nil || len(result.Houses) == 0 {
			t.Fatal(city, r.Code, r.Body)
		}
		comparisons := 0
		for _, h := range result.Houses {
			for field, legacy := range h.ResearchInfo {
				if field != "purpose" && field != "original_purpose" && field != "years" && field != "architect" && field != "style" {
					continue
				}
				if legacy.Confidence != "source_reported" || legacy.Value == "" {
					continue
				}
				got := h.BuildingFacts[field]
				found := false
				for _, source := range got.Sources {
					if source.Value == legacy.Value && source.Source.URL == legacy.Source.URL && source.Confidence == "source_reported" {
						found = true
					}
				}
				if !found {
					t.Errorf("%s %s did not retain %s: legacy=%+v canonical=%+v", city, h.FeatureID, field, legacy, got)
				}
				comparisons++
			}
		}
		t.Logf("%s: %d curated/historical building-source fields compared across %d actual cards", city, comparisons, len(result.Houses))
		if comparisons == 0 {
			t.Fatal("no source facts reviewed", city)
		}
	}
	// The site/organization facts remain separate and do not become building purpose/year.
	site := request(app, "GET", "/v1/feature/bangkok-osm-way-680735864?city=bangkok", "")
	if site.Code != 200 || json.Unmarshal(site.Body.Bytes(), &d) != nil {
		t.Fatal(site.Code, site.Body)
	}
	if len(d.House.SiteInfo) == 0 || d.BuildingFacts["purpose"].Value != "" || d.BuildingFacts["years"].Value != "" {
		t.Fatal("site leakage", d)
	}
}
