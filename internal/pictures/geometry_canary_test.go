package pictures

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

type geometryCanaryStudio struct {
	Studio
	studies     atomic.Int32
	paints      atomic.Int32
	noGeometry  bool
	studyErr    error
	paintErr    error
	prompt      chan string
	beforePaint func()
}

func (s *geometryCanaryStudio) Study(ctx context.Context, prompt string, photos [][]byte) (string, error) {
	n := s.studies.Add(1)
	if len(photos) != 1 {
		panic("canary must only send pinned photo")
	}
	if s.studyErr != nil {
		return "", s.studyErr
	}
	if n == 1 {
		if s.noGeometry {
			return `{"matching":[1],"facts":[{"kind":"shape","text":"Видимый центр","photos":[1]}]}`, nil
		}
		return `{"matching":[1],"facts":[{"kind":"view","text":"Фронтальный вид","photos":[1]},{"kind":"shape","text":"Симметричный горизонтальный силуэт","photos":[1]},{"kind":"detail","text":"Круглый фонтан перед зданием","photos":[1]},{"kind":"aspect","text":"very_wide","photos":[1]},{"kind":"massing","text":"Два длинных низких крыла, центр выше крыльев","photos":[1]}]}`, nil
	}
	if n == 2 {
		return `{"accepted":[1,2,3,4],"whole_photos":[1]}`, nil
	}
	panic("more than two paid vision calls")
}
func (s *geometryCanaryStudio) Paint(ctx context.Context, prompt string) ([]byte, error) {
	s.paints.Add(1)
	if s.beforePaint != nil {
		s.beforePaint()
	}
	if s.prompt != nil {
		s.prompt <- prompt
	}
	if s.paintErr != nil {
		return nil, s.paintErr
	}
	var b bytes.Buffer
	e := png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)))
	return b.Bytes(), e
}

func canaryHouse(now time.Time) houses.House {
	lat, lon := 13.7271, 100.5152
	return houses.House{CityID: GeometryCanaryCity, FeatureID: GeometryCanaryFeature, Name: "ไปรษณีย์กลาง", Address: "1160, ถนนเจริญกรุง, 10500", Lat: &lat, Lon: &lon, Photo: &houses.Photo{
		Source: "https://thumb.wikimedia.org/wikipedia/commons/thumb/a/ab/" + geometryCanaryFile + "/960px-" + geometryCanaryFile,
		Page:   geometryCanaryPage, Author: "Supanut Arunoprayote", License: "CC BY 4.0", LicenseURL: "https://creativecommons.org/licenses/by/4.0", CheckedAt: now.UTC().Format(time.RFC3339), CoordinateKind: "building_subject", IdentityBasis: "reviewed_exact_subject", SubjectID: GeometryCanaryFeature, SourceSHA1: geometryCanarySHA,
	}}
}
func waitCanary(t *testing.T, s *Service, h houses.House, want Status) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		p, e := s.LookGeometryCanary(h)
		if e != nil {
			t.Fatal(e)
		}
		if p.Status != Drawing {
			if p.Status != want {
				t.Fatal(p.Status, want)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("canary did not finish")
		}
		time.Sleep(time.Millisecond)
	}
}
func TestGeometryCanaryOneExactAttemptNoPairAndOldDrawingsPreserved(t *testing.T) {
	now := time.Now()
	h := canaryHouse(now)
	if h.ID() != GeometryCanaryHouse || !geometryCanaryPhoto(h, now) {
		t.Fatal(h)
	}
	studio := &geometryCanaryStudio{prompt: make(chan string, 1)}
	dir := t.TempDir()
	s, e := NewService(dir, Cities["spb"], studio, 20)
	if e != nil {
		t.Fatal(e)
	}
	s.SetGeometryCanaryEnabled(true)
	reserve := 0
	finish := make(chan bool, 1)
	s.SetApproximateReservation(func(city, id, kind string) error {
		if city != GeometryCanaryCity || id != GeometryCanaryFeature || kind != "geometry" {
			t.Fatal(city, id, kind)
		}
		reserve++
		return nil
	}, func(city, id, kind string, success bool) {
		if kind != "geometry" {
			panic("wrong reservation kind")
		}
		finish <- success
	}, now.Add(time.Hour))
	// Existing regular files stay byte for byte untouched.
	if e = write(s.path(h.ID(), ".jpg"), []byte("classic existing")); e != nil {
		t.Fatal(e)
	}
	if e = write(s.path(h.ID()+betaSuffix, ".jpg"), []byte("beta existing")); e != nil {
		t.Fatal(e)
	}
	loads := atomic.Int32{}
	s.load = func(_ context.Context, p WebPhoto) ([]byte, error) {
		loads.Add(1)
		if p.Image != h.Photo.Source || p.Page != geometryCanaryPage {
			panic("unreviewed photo")
		}
		return []byte("pinned synthetic reference"), nil
	}
	if e := s.GeometryCanaryStatus(h); !e.Available || e.Status != "absent" || e.ReservedMilliRub != 110000 {
		t.Fatal(e)
	}
	if p, e := s.StartGeometryCanary(h, "visitor", false); p.Status != Unknown || e != nil || reserve != 0 {
		t.Fatal(p, e, reserve)
	}
	bad := h
	cp := *h.Photo
	cp.Usage = houses.PhotoDisplayOnly
	bad.Photo = &cp
	if p, _ := s.StartGeometryCanary(bad, "owner", true); p.Status != Unknown || reserve != 0 {
		t.Fatal(p, reserve)
	}
	if p, e := s.StartGeometryCanary(h, "owner", true); p.Status != Drawing || e != nil {
		t.Fatal(p, e)
	}
	p, e := s.StartGeometryCanary(h, "owner", true)
	if e != nil || (p.Status != Drawing && p.Status != Ready) {
		t.Fatal(p, e)
	}
	waitCanary(t, s, h, Ready)
	if ok := <-finish; !ok || reserve != 1 || studio.studies.Load() != 2 || studio.paints.Load() != 1 || loads.Load() != 1 {
		t.Fatal(ok, reserve, studio.studies.Load(), studio.paints.Load(), loads.Load())
	}
	prompt := <-studio.prompt
	if !strings.Contains(prompt, "ширина более чем втрое больше высоты") || !strings.Contains(prompt, "Два длинных низких крыла") || strings.Contains(prompt, "фонтан") {
		t.Fatal(prompt)
	}
	old, _ := s.Look(h)
	beta, _ := s.LookBeta(h)
	if string(old.File) != "classic existing" || string(beta.File) != "beta existing" {
		t.Fatal("old variants altered")
	}
	if story, e := s.StoryGeometryCanary(h); e != nil || story == nil || !story.GeometryCanary || story.Outcome != "ready" || story.Photos != 1 || story.Photo == nil || story.Photo.Page != geometryCanaryPage || len(story.Sources) != 1 {
		t.Fatal(story, e)
	}
	if orders, e := s.Orders("owner"); e != nil || len(orders) != 0 {
		t.Fatal("canary leaked into ordinary orders", orders, e)
	}
	// Read only after disable/deadline, never redraw.
	restart, e := NewService(dir, Cities["spb"], studio, 20)
	if e != nil {
		t.Fatal(e)
	}
	restart.Resume(func(string, string, string) (houses.House, bool) { panic("no canary replay or lookup") })
	waitCanary(t, restart, h, Ready)
	if status := restart.GeometryCanaryStatus(h); status.Available || status.Status != "ready" {
		t.Fatal(status)
	}
	if studio.paints.Load() != 1 {
		t.Fatal("replayed")
	}
}

func TestGeometryCanaryUnknownAnd429NeverRetry(t *testing.T) {
	for _, tc := range []struct {
		name   string
		studio *geometryCanaryStudio
		want   Status
	}{
		{"missing geometry", &geometryCanaryStudio{noGeometry: true}, Unknown},
		{"429 rejected", &geometryCanaryStudio{studyErr: &statusError{code: 429, providerCode: "resource_exhausted", retryAfter: time.Second}}, Failed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := canaryHouse(time.Now())
			dir := t.TempDir()
			s, e := NewService(dir, Cities["spb"], tc.studio, 20)
			if e != nil {
				t.Fatal(e)
			}
			s.SetGeometryCanaryEnabled(true)
			reserved := 0
			finish := make(chan bool, 1)
			s.SetApproximateReservation(func(string, string, string) error { reserved++; return nil }, func(string, string, string, bool) { finish <- false }, time.Now().Add(time.Hour))
			s.load = func(context.Context, WebPhoto) ([]byte, error) { return []byte("synthetic"), nil }
			if p, e := s.StartGeometryCanary(h, "owner", true); p.Status != Drawing || e != nil {
				t.Fatal(p, e)
			}
			waitCanary(t, s, h, tc.want)
			<-finish
			if p, _ := s.StartGeometryCanary(h, "owner", true); p.Status != tc.want || reserved != 1 || tc.studio.studies.Load() != 1 || tc.studio.paints.Load() != 0 {
				t.Fatal(p, reserved, tc.studio.studies.Load(), tc.studio.paints.Load())
			}
			story, e := s.StoryGeometryCanary(h)
			if e != nil || story == nil || !story.GeometryCanary || story.Reason == "" {
				t.Fatal(story, e)
			}
			journal := s.Problems(ProblemFilter{Algorithm: "geometry_canary"})
			if len(journal.Problems) != 1 {
				t.Fatal(journal)
			}
		})
	}
}

func TestGeometryCanaryExactPinAndDeadline(t *testing.T) {
	now := time.Now()
	for _, mutate := range []func(*houses.House){
		func(h *houses.House) { h.FeatureID = "bangkok-osm-way-1" },
		func(h *houses.House) { h.Photo.SourceSHA1 = "different" },
		func(h *houses.House) { h.Photo.CheckedAt = now.Add(-31 * 24 * time.Hour).Format(time.RFC3339) },
		func(h *houses.House) { h.Photo.Source += "?secret=bad" },
		func(h *houses.House) { h.Photo.License = "CC BY-SA 4.0" },
		func(h *houses.House) { h.Name = "different" },
		func(h *houses.House) { h.Photo.SubjectID = "different" },
		func(h *houses.House) { h.Photo = nil },
	} {
		h := canaryHouse(now)
		mutate(&h)
		if geometryCanaryPhoto(h, now) {
			t.Fatal("wrong source accepted", h)
		}
	}
	s, e := NewService(t.TempDir(), Cities["spb"], &geometryCanaryStudio{}, 20)
	if e != nil {
		t.Fatal(e)
	}
	s.SetGeometryCanaryEnabled(true)
	s.SetApproximateReservation(func(string, string, string) error { panic("late budget reservation") }, func(string, string, string, bool) { panic("late finish") }, now.Add(15*time.Minute))
	if p, _ := s.StartGeometryCanary(canaryHouse(now), "owner", true); p.Status != Limited {
		t.Fatal(p)
	}
	studio := &geometryCanaryStudio{}
	j := &job{Studio: studio, geometryCanary: true}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e := j.Study(ctx, "x", [][]byte{[]byte("1")}); e == nil {
		t.Fatal("paid after deadline")
	}
	j.canaryStudies = 2
	if _, e := j.Paint(ctx, "x"); e == nil || studio.studies.Load() != 0 || studio.paints.Load() != 0 {
		t.Fatal(e)
	}
}

func TestGeometryCanaryQueuedRestartNeverReplays(t *testing.T) {
	studio := &geometryCanaryStudio{}
	dir := t.TempDir()
	s, e := NewService(dir, Cities["spb"], studio, 20)
	if e != nil {
		t.Fatal(e)
	}
	h := canaryHouse(time.Now())
	known := &record{GeometryCanary: true, CanaryPhoto: h.Photo, CanaryOutcome: "pending", NightReserved: true, NightDeadline: time.Now().Add(time.Hour)}
	raw, e := json.Marshal(known)
	if e != nil {
		t.Fatal(e)
	}
	id := GeometryCanaryHouse + geometryCanarySuffix
	if e = writeDurable(s.path(id, ".json"), raw); e != nil {
		t.Fatal(e)
	}
	s.mutex.Lock()
	s.queue.Tries[id] = 1
	e = s.saveQueue()
	s.mutex.Unlock()
	if e != nil {
		t.Fatal(e)
	}
	restart, e := NewService(dir, Cities["spb"], studio, 20)
	if e != nil {
		t.Fatal(e)
	}
	restart.SetGeometryCanaryEnabled(true)
	restart.SetApproximateReservation(func(string, string, string) error { panic("night replay") }, func(string, string, string, bool) { panic("night ledger owns recovery") }, time.Now().Add(time.Hour))
	restart.Resume(func(string, string, string) (houses.House, bool) { panic("no canary replay") })
	waitCanary(t, restart, h, Failed)
	if p, _ := restart.StartGeometryCanary(h, "owner", true); p.Status != Failed || studio.studies.Load() != 0 || studio.paints.Load() != 0 {
		t.Fatal(p)
	}
	story, e := restart.StoryGeometryCanary(h)
	if e != nil || story == nil || story.Reason != "interrupted_unknown" {
		t.Fatal(story, e)
	}
}

func TestGeometryCanaryReportedUsageBoundAndLegacyContract(t *testing.T) {
	for _, tc := range []struct {
		usage                  string
		wantErr                bool
		reports, input, output int
	}{
		{`{"prompt_tokens":1234,"completion_tokens":100}`, false, 1, 1234, 100},
		{`null`, false, 0, 0, 0},
		{`{"prompt_tokens":262145,"completion_tokens":100}`, true, 0, 0, 0},
		{`{"prompt_tokens":1234,"completion_tokens":4097}`, true, 0, 0, 0},
		{`{"prompt_tokens":"bad","completion_tokens":100}`, true, 0, 0, 0},
	} {
		y, body := yandexServer(t, "/chat/completions", 200, `{"choices":[{"message":{"content":"{}"},"finish_reason":"stop"}],"usage":`+tc.usage+`}`)
		u := &GeometryCanaryUsage{}
		ctx := context.WithValue(context.Background(), canaryUsageKey{}, u)
		_, e := y.Study(ctx, "prompt", [][]byte{[]byte("one")})
		if (e != nil) != tc.wantErr || u.VisionUsageReports != tc.reports || u.InputTokens != tc.input || u.OutputTokens != tc.output {
			t.Fatal(e, u, tc)
		}
		if (*body)["model"] != "gpt://folder/qwen3.6-35b-a3b" || (*body)["max_completion_tokens"] != float64(4096) || (*body)["reasoning_effort"] != "none" {
			t.Fatal(*body)
		}
		// Non-canary flows ignore provider usage metadata exactly as before.
		if _, e = y.Study(context.Background(), "prompt", [][]byte{[]byte("one")}); e != nil {
			t.Fatal("legacy flow changed", e)
		}
	}
}

// Simulate a terminal metadata write failing after an accepted evidence record.
// The synthetic ART output must be retained, but night must stop, never replay.
func TestGeometryCanaryTerminalStorageFailureStopsNightKeepsJPEG(t *testing.T) {
	now := time.Now()
	studio := &geometryCanaryStudio{}
	s, e := NewService(t.TempDir(), Cities["spb"], studio, 20)
	if e != nil {
		t.Fatal(e)
	}
	s.SetGeometryCanaryEnabled(true)
	h := canaryHouse(now)
	s.load = func(context.Context, WebPhoto) ([]byte, error) { return []byte("synthetic exact photo"), nil }
	finished := make(chan string, 1)
	var reserved atomic.Int32
	s.SetApproximateReservation(func(city, id, kind string) error { reserved.Add(1); return nil }, func(city, id, kind string, success bool) { finished <- "ordinary_finish" }, now.Add(time.Hour))
	s.SetGeometryCanaryStorageFailure(func(city, id, kind string) {
		if city != GeometryCanaryCity || id != GeometryCanaryFeature || kind != "geometry" {
			finished <- "bad_identity"
			return
		}
		finished <- "storage_failure"
	})
	// Replace the metadata target with a directory only after the pre-ART
	// evidence write. The .jpg destination remains writable.
	studio.beforePaint = func() {
		path := canaryRecordPath(s)
		if e := os.Remove(path); e != nil {
			panic(e)
		}
		if e := os.Mkdir(path, 0700); e != nil {
			panic(e)
		}
	}
	if p, e := s.StartGeometryCanary(h, "owner", true); e != nil || p.Status != Drawing {
		t.Fatal(p, e)
	}
	select {
	case reason := <-finished:
		if reason != "storage_failure" {
			t.Fatal(reason)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("terminal fail-closed callback not delivered")
	}
	jpg, e := os.ReadFile(s.path(h.ID()+geometryCanarySuffix, ".jpg"))
	if e != nil || len(jpg) == 0 {
		t.Fatal("completed JPEG lost", e)
	}
	if p, _ := s.StartGeometryCanary(h, "owner", true); p.Status != Failed || reserved.Load() != 1 || studio.studies.Load() != 2 || studio.paints.Load() != 1 {
		t.Fatal(p, reserved.Load(), studio.studies.Load(), studio.paints.Load())
	}
}

func TestGeometryCanaryIncompleteMetadataNeverClaimsCompleteUsage(t *testing.T) {
	s, e := NewService(t.TempDir(), Cities["spb"], &geometryCanaryStudio{}, 20)
	if e != nil {
		t.Fatal(e)
	}
	h := canaryHouse(time.Now())
	r := &record{GeometryCanary: true, CanaryOutcome: "pending", CanaryPhoto: h.Photo, CanaryUsage: &GeometryCanaryUsage{VisionCalls: 2}}
	if e = s.saveCanary(r); e != nil {
		t.Fatal(e)
	}
	if e = write(s.path(h.ID()+geometryCanarySuffix, ".jpg"), []byte("existing synthetic JPEG")); e != nil {
		t.Fatal(e)
	}
	if p, e := s.LookGeometryCanary(h); e != nil || p.Status != Ready {
		t.Fatal(p, e)
	}
	if status := s.GeometryCanaryStatus(h); status.Status != "ready" || status.Reason != "storage_failed" || status.Available {
		t.Fatal(status)
	}
	if story, e := s.StoryGeometryCanary(h); e != nil || story == nil || story.Outcome != "unknown" || story.Reason != "storage_failed" || story.CanaryUsage != nil {
		t.Fatal(story, e)
	}
}
