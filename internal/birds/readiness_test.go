package birds

import (
	"bytes"
	"log"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBirdSyncLockContention(t *testing.T) {
	path := filepath.Join(t.TempDir(), ".sync.lock")
	first, err := lockBirdSync(path)
	if err != nil {
		t.Fatal(err)
	}
	if second, err := lockBirdSync(path); err == nil {
		_ = second.Close()
		t.Fatal("same persistent directory accepted two workers")
	}
	_ = first.Close()
	second, err := lockBirdSync(path)
	if err != nil {
		t.Fatal(err)
	}
	_ = second.Close()
	if lock, err := lockBirdSync(filepath.Join(path, "invalid")); err == nil {
		_ = lock.Close()
		t.Fatal("unavailable store activated")
	}
}

func TestAggregateHomeReadiness(t *testing.T) {
	s := fixtureMediaService(t)
	fixtureMediaWithBucket(t, s)
	current := time.Now().UTC()
	codes := []string{"comkin1", "litegr", "unknown", "comkin1", "../invalid"}
	taxa := taxonomy{Species: map[string]taxon{
		"comkin1": {Code: "comkin1", Scientific: fixtureMediaSci, Russian: "Зимородок"},
		"litegr":  {Code: "litegr", Scientific: "Egretta garzetta", English: "Little Egret"},
	}}
	photo := Media{Author: "Fixture Author", Source: "iNaturalist", SourceURL: "https://www.inaturalist.org/photos/123", License: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Key: "birds/v1/photo", ThumbnailKey: "birds/v1/thumb"}
	audio := Media{Author: "Fixture Author", Source: "xeno-canto", SourceURL: "https://xeno-canto.org/321", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Key: "birds/v1/audio"}
	invalid := Media{Source: "iNaturalist", License: "©", Key: "birds/v1/invalid"}
	s.assets["comkin1"] = asset{Scientific: fixtureMediaSci, Checked: current, Retry: current.Add(time.Hour), Data: MediaResult{Photos: []Media{invalid, photo}, Recordings: []Media{audio}}}
	s.assets["litegr"] = asset{Scientific: "Other taxon", Checked: current, Data: MediaResult{Photos: []Media{photo}, Recordings: []Media{audio}}}
	s.icons = map[string]icon{"comkin1": {Scientific: fixtureMediaSci, Digest: strings.Repeat("a", 64)}, "litegr": {Scientific: "Other taxon", Digest: strings.Repeat("a", 64)}}
	got := s.homeReadiness(codes, taxa)
	want := readiness{listed: 3, catalogued: 2, photos: 1, bucketPhotos: 1, audio: 1, icons: 1, russian: 1, pending: 2, retry: 1}
	if got != want {
		t.Fatal(got, want)
	}
	// No catalogue yet: no misleading zero-readiness log.
	var logBuffer bytes.Buffer
	old := log.Writer()
	log.SetOutput(&logBuffer)
	defer log.SetOutput(old)
	s.reportHomeReadiness()
	if logBuffer.Len() != 0 {
		t.Fatal("reported nonexistent catalogue")
	}
	if err := save(s.dir, "list_"+home, snapshot[[]string]{Data: codes, At: current}); err != nil {
		t.Fatal(err)
	}
	s.reportHomeReadiness()
	if logBuffer.Len() != 0 {
		t.Fatal("reported without taxonomy")
	}
	if err := save(s.dir, "taxonomy", snapshot[taxonomy]{Data: taxa, At: current}); err != nil {
		t.Fatal(err)
	}
	s.reportHomeReadiness()
	for _, want := range []string{"region=TH-84", "listed=3", "catalogued=2", "photo_metadata=1", "audio_metadata=1", "russian_names=1", "pending=2", "retry=1", "stale=false"} {
		if !strings.Contains(logBuffer.String(), want) {
			t.Fatal("missing aggregate", want)
		}
	}
	for _, bad := range []string{"comkin1", "litegr", "Fixture Author", photo.Key, photo.SourceURL, audio.SourceURL, "test-xc-sample"} {
		if strings.Contains(logBuffer.String(), bad) {
			t.Fatal("private source detail in readiness log")
		}
	}
}

func TestReloadBirdMediaAfterWorkerHandoff(t *testing.T) {
	s, env := testGuide(t)
	next := Open(env)
	value := asset{Scientific: fixtureMediaSci, Checked: time.Now(), Data: MediaResult{Russian: "Зимородок"}}
	if err := save(s.dir, "asset_comkin1", value); err != nil {
		t.Fatal(err)
	}
	// Process opened before previous writer had checkpointed.
	if len(next.assets) != 0 {
		t.Fatal("unexpected initial state")
	}
	next.reloadMediaState()
	if next.assets["comkin1"].Data.Russian != value.Data.Russian {
		t.Fatal("new writer did not reload persisted checkpoint")
	}
}
