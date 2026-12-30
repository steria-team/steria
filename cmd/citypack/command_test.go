package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

// Run the command in its own process so flag parsing and log.Fatal have
// exactly their normal exit behavior, including on a failed import.
func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "citypack" {
		os.Args = os.Args[1:]
		main()
		return
	}
	os.Exit(m.Run())
}

func TestCitypackRetryAfterRejectedImport(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	input := filepath.Join(t.TempDir(), "buildings.geojson")
	out := t.TempDir()
	const snapshot = "2026-12-26T00:00:00Z"
	args := []string{"citypack", "-city", "bangkok", "-snapshot", snapshot, "-input", input, "-out", out}
	run := func(wantCode int, diagnostic string, extra ...string) {
		t.Helper()
		output, err := exec.CommandContext(t.Context(), exe, append(args, extra...)...).CombinedOutput()
		code := 0
		if err != nil {
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatal(err)
			}
			code = exit.ExitCode()
		}
		if code != wantCode || !strings.Contains(string(output), diagnostic) {
			t.Fatalf("citypack %v: exit %d, output %q; want exit %d containing %q", extra, code, output, wantCode, diagnostic)
		}
	}

	const feature = `{"type":"Feature","id":"bangkok-osm-way-42","geometry":{"type":"Point","coordinates":[100.51,13.73]},"properties":{"name":"Fixture Hall","source":"OpenStreetMap","source_url":"https://www.openstreetmap.org/way/42"}}`
	writeCollection := func(features string) {
		t.Helper()
		if err := os.WriteFile(input, []byte(`{"type":"FeatureCollection","features":[`+features+`]}`), 0600); err != nil {
			t.Fatal(err)
		}
	}
	writeCollection(feature + "," + feature)
	run(1, "duplicate stable feature ID")
	files, err := os.ReadDir(out)
	if err != nil || len(files) != 0 {
		t.Fatalf("failed import left output %v, err %v", files, err)
	}

	writeCollection(feature)
	landmarks := filepath.Join(t.TempDir(), "landmarks.json")
	const sidecar = `{"version":1,"city":"bangkok","cards":[{"id":"hall","name_en":"Fixture Hall","scope":"building","link_semantics":"mapped physical building","related_footprint_id":"bangkok-osm-way-42","claims":{"current_use":{"value":"Museum","publisher":"Fixture archive","source_url":"https://fixture.example/hall"}}}]}`
	if err := os.WriteFile(landmarks, []byte(sidecar), 0600); err != nil {
		t.Fatal(err)
	}
	run(1, "HOITH sidecar only for Moscow", "-hoith", landmarks)
	run(1, "invalid Bangkok OSM sidecar", "-osm", landmarks)
	run(0, "", "-landmarks", landmarks)
	run(1, "output pack already exists")

	catalog, err := citymap.Load("", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer catalog.Close()
	if err := catalog.EnableMetropolises(out); err != nil {
		t.Fatal(err)
	}
	detail, ok := catalog.Lookup("bangkok", "Fixture Hall")
	if !ok || detail.ID != "bangkok-osm-way-42" || len(detail.Sources) < 1 || detail.Sources[0].Snapshot != snapshot || detail.Info["purpose"].Value != "Museum" || detail.Info["purpose"].Confidence != "source_reported" {
		t.Fatalf("published pack after refused overwrite: %+v, found %t", detail, ok)
	}
}
