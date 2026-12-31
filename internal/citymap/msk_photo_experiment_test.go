package citymap

import (
	"os"
	"testing"
)

func TestMskPhotoExperimentActualPack(t *testing.T) {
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
	if m.metro["msk"] == nil {
		t.Skip("Moscow pack not supplied")
	}
	for _, id := range []string{"msk-osm-way-31251336", "msk-osm-way-39690142", "msk-osm-way-503287431", "msk-osm-relation-15540951", "msk-osm-way-31793990"} {
		if m.MoscowPhotoExperimentAddress(id) == "" {
			f, _ := m.Feature("msk", id)
			t.Fatal("exact pack binding mismatch", id, f)
		}
	}
	if m.MoscowPhotoExperimentAddress("msk-osm-way-525472146") != "" {
		t.Fatal("addressless target authorized")
	}
}
