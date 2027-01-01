package httpapi

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestSamuiSiteAddressesOwnerAndGuest(t *testing.T) {
	t.Setenv("PUBLIC_READ_ONLY_ENABLED", "true")
	t.Setenv("PUBLIC_READ_ONLY_EMERGENCY_OFF", "")
	t.Setenv("OWNER_ONLY_EMERGENCY_OFF", "")
	dir := filepath.Join("..", "..", "map-data")
	m, err := citymap.Load(dir, nil, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	if err := m.EnableOSMEnrichment(dir); err != nil {
		t.Fatal(err)
	}
	s := localVisitors(t)
	app := NewOwnerOnlyDefault(nil, nil, nil, nil, "", s, m)
	for _, who := range []string{"owner", "visitor"} {
		for _, path := range []string{"/v1/feature/samui-osm-way-528664033?city=samui", "/v1/feature/samui-osm-way-528664033?city=samui&enrichment=1"} {
			r := sessionRequest(app, "GET", path, visitorSession(t, s, who))
			var d citymap.Detail
			if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &d) != nil {
				t.Fatal(who, path, r.Code, r.Body)
			}
			fact := d.SiteInfo["address"]
			if !strings.Contains(fact.Value, "Tops Daily · เลขที่ 51/5") ||
				fact.Source.SourceID != "b745aeba-a4b2-40df-9998-038a1b9b85cb" ||
				fact.Source.License != "CDLA-Permissive-2.0" || fact.Precision != "associated_site_address" ||
				fact.Confidence != "source_reported" || fact.IsVerified() ||
				d.Address != "" || d.BuildingFacts["address"].Value != "" {
				t.Fatal(who, r.Body)
			}
			b, _ := json.Marshal(d.House)
			var h houses.House
			if json.Unmarshal(b, &h) != nil || h.SiteInfo["address"].Value != fact.Value || h.Address != "" || h.BuildingFacts["address"].Value != "" {
				t.Fatal(who, string(b))
			}
		}
	}
}
