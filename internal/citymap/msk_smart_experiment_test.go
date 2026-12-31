package citymap

import (
	"os"
	"testing"
)

func TestMskSmartActualPack(t *testing.T) {
	dir := os.Getenv("METRO_REAL_PACK_DIR")
	if dir == "" {
		t.Skip("actual pack not supplied")
	}
	m, e := Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	if m.metro["msk"] == nil {
		t.Skip("Moscow pack not supplied")
	}
	for _, id := range []string{"msk-osm-way-48287945", "msk-osm-way-51259124", "msk-osm-way-34319966", "msk-osm-way-40445939"} {
		if m.MoscowSmartExperimentAddress(id) == "" {
			f, _ := m.Feature("msk", id)
			t.Fatal("pack mismatch", id, f)
		}
	}
	if m.MoscowSmartExperimentAddress("msk-osm-relation-368313") != "" {
		t.Fatal("outside exact trial")
	}
}
