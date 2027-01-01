package pictures

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

type approximateStudio struct {
	Studio
	calls      atomic.Int32
	prompt     chan string
	gate       chan struct{}
	paintError error
}

func (f *approximateStudio) Paint(ctx context.Context, prompt string) ([]byte, error) {
	f.calls.Add(1)
	if f.prompt != nil {
		f.prompt <- prompt
	}
	if f.gate != nil {
		select {
		case <-f.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if f.paintError != nil {
		return nil, f.paintError
	}
	var b bytes.Buffer
	e := png.Encode(&b, image.NewGray(image.Rect(0, 0, 8, 8)))
	return b.Bytes(), e
}
func approxHouse(city string) houses.House {
	style := "Конструктивизм"
	if city == "spb" {
		return houses.House{Address: "Невский проспект, 28", Style: &style}
	}
	f := houses.ResearchFact{Value: style, Confidence: "source_reported", Source: houses.ResearchSource{URL: "https://example.org/building", Title: "Official inventory"}, Evidence: "source_dataset"}
	return houses.House{CityID: city, FeatureID: city + "-osm-way-123", Address: "Street 28", ApproximateIdentity: true, BuildingFacts: houses.BuildBuildingFacts(map[string][]houses.ResearchFact{"style": {f}})}
}

func waitApprox(t *testing.T, s *Service, h houses.House, expected Status) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		p, e := s.LookApproximate(h)
		if e != nil {
			t.Fatal(e)
		}
		if p.Status != Drawing {
			if p.Status != expected {
				t.Fatal(p.Status, expected)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("approximate drawing did not complete")
		}
		time.Sleep(time.Millisecond)
	}
}

func TestApproximateAllCitiesNoPhotoOrVision(t *testing.T) {
	for _, city := range []string{"spb", "msk", "mytishchi", "bangkok", "samui"} {
		t.Run(city, func(t *testing.T) {
			studio := &approximateStudio{prompt: make(chan string, 1), gate: make(chan struct{})}
			dir := t.TempDir()
			s, e := NewService(dir, Cities["spb"], studio, 1)
			if e != nil {
				t.Fatal(e)
			}
			h := approxHouse(city)
			if city == "mytishchi" {
				h = approxHouse("msk")
				h.DistrictID, h.Address = "mytishchi", "Мытищи, улица Мира, 28"
			}
			if city == "bangkok" {
				h.Photo = &houses.Photo{Source: "https://example.org/never-download.jpg", Usage: houses.PhotoDisplayOnly}
			}
			s.load = func(context.Context, WebPhoto) ([]byte, error) { panic("no photo input permitted") }
			if p, _ := s.StartApproximate(h, "u", false); p.Status != Unknown {
				t.Fatal(p)
			}
			s.SetApproximateEnabled(true)
			if p, _ := s.LookApproximate(h); p.Status != Absent || studio.calls.Load() != 0 {
				t.Fatal(p)
			}
			if p, _ := s.StartApproximate(h, "", false); p.Status != Unknown {
				t.Fatal("anonymous start", p)
			}
			if p, e := s.StartApproximate(h, "u", false); p.Status != Drawing || e != nil {
				t.Fatal(p, e)
			}
			prompt := <-studio.prompt
			if !validImagePrompt(prompt) || !strings.Contains(prompt, "Конструктивизм") || !strings.Contains(prompt, "не точная реконструкция") || strings.Contains(prompt, h.Address) {
				t.Fatal(prompt)
			}
			if p, e := s.StartApproximate(h, "another", false); p.Status != Drawing || e != nil {
				t.Fatal(p, e)
			}
			close(studio.gate)
			waitApprox(t, s, h, Ready)
			if studio.calls.Load() != 1 || s.started != 1 {
				t.Fatal(studio.calls.Load(), s.started)
			}
			if p, _ := s.Look(h); p.Status != Absent {
				t.Fatal("classic touched", p)
			}
			if p, _ := s.LookBeta(h); p.Status != Absent {
				t.Fatal("beta touched", p)
			}
			story, e := s.StoryApproximate(h)
			if e != nil || story == nil || !story.Approximate || story.Photos != 0 || story.Photo != nil || len(story.SourceFacts) != 1 || len(story.Sources) != 1 {
				t.Fatal(story, e)
			}
			order, e := s.Orders("another")
			if e != nil || len(order) != 1 || order[0].Variant != "approximate" || order[0].Status != Ready {
				t.Fatal(order, e)
			}
			// A later missing fact never deletes an already available approximate image.
			h.BuildingFacts = nil
			h.Style = nil
			if available, exists, _ := s.ApproximateCapability(h); available || !exists {
				t.Fatal(available, exists)
			}
			restarted, e := NewService(dir, Cities["spb"], studio, 1)
			if e != nil {
				t.Fatal(e)
			}
			restarted.SetApproximateEnabled(true)
			restarted.Resume(func(string, string, string) (houses.House, bool) { return houses.House{}, false })
			waitApprox(t, restarted, h, Ready)
			if studio.calls.Load() != 1 {
				t.Fatal("replayed completed drawing")
			}
		})
	}
}

func TestApproximateRejectsMissingSourceAndScope(t *testing.T) {
	h := approxHouse("samui")
	h.ApproximateIdentity = false
	if rec, reason := approximatePlan(h); rec != nil || reason != "unidentified_building" {
		t.Fatal(rec, reason)
	}
	h = approxHouse("samui")
	for _, confidence := range []string{"map_derived", "unknown", "conflict"} {
		h.BuildingFacts["style"] = houses.BuildingFact{Value: "Барокко", Confidence: confidence, Sources: []houses.ResearchFact{{Value: "Барокко", Confidence: confidence, Source: houses.ResearchSource{URL: "https://example.org/other"}}}}
		if rec, reason := approximatePlan(h); rec != nil || reason != "description_required" {
			t.Fatal(rec, reason)
		}
	}
	h.BuildingFacts = nil
	h.SiteInfo = map[string]houses.ResearchFact{"purpose": {Value: "Hotel", Confidence: "verified", Source: houses.ResearchSource{URL: "https://example.org/site"}}}
	h.ResearchInfo = map[string]houses.ResearchFact{"years": {Value: "1900", Confidence: "verified", Source: houses.ResearchSource{URL: "https://example.org/year"}}}
	if rec, reason := approximatePlan(h); rec != nil || reason != "description_required" {
		t.Fatal(rec, reason)
	}
	h.ResearchInfo["purpose"] = houses.ResearchFact{Value: "Hotel", Confidence: "ai_found", Source: houses.ResearchSource{URL: "https://example.org/building"}}
	rec, reason := approximatePlan(h)
	if rec == nil || reason != "" || !strings.Contains(rec.Prompt, "Hotel") || strings.Contains(rec.Prompt, "1900") || strings.Contains(rec.Prompt, "site") {
		t.Fatal(rec, reason)
	}
}

func TestApproximateNightBudgetDeadlineAndNoReplay(t *testing.T) {
	studio := &approximateStudio{paintError: errProviderFiltered}
	dir := t.TempDir()
	s, e := NewService(dir, Cities["spb"], studio, 10)
	if e != nil {
		t.Fatal(e)
	}
	s.SetApproximateEnabled(true)
	h := approxHouse("msk")
	reserve, finish := 0, make(chan bool, 1)
	s.SetApproximateReservation(func(city, id, kind string) error {
		reserve++
		if city != "msk" || id != h.FeatureID || kind != "approximate" {
			t.Fatal(city, id, kind)
		}
		return nil
	}, func(city, id, kind string, success bool) { finish <- success }, time.Now().Add(time.Minute))
	if p, e := s.StartApproximate(h, "owner", true); p.Status != Drawing || e != nil {
		t.Fatal(p, e)
	}
	waitApprox(t, s, h, Failed)
	if ok := <-finish; ok || reserve != 1 || studio.calls.Load() != 1 {
		t.Fatal(ok, reserve, studio.calls.Load())
	}
	probs := s.Problems(ProblemFilter{Algorithm: "approximate", Status: "failed"})
	if len(probs.Problems) != 1 || probs.Problems[0].Category != "refused" {
		t.Fatal(probs)
	}
	h.FeatureID = "msk-osm-way-456"
	s.SetApproximateReservation(func(string, string, string) error { return errors.New("budget exhausted") }, func(string, string, string, bool) { panic("not reserved") }, time.Now().Add(time.Minute))
	if p, _ := s.StartApproximate(h, "owner", true); p.Status != Limited || studio.calls.Load() != 1 {
		t.Fatal(p)
	}
	s.SetApproximateReservation(func(string, string, string) error { panic("past deadline") }, func(string, string, string, bool) { panic("not reserved") }, time.Now().Add(-time.Minute))
	if p, _ := s.StartApproximateNight(h, "owner", true); p.Status != Limited {
		t.Fatal(p)
	}
	// Simulate committed plan/queue without a worker: reserved night attempts
	// are not replayed, even when the in-flight marker is absent.
	known, _ := approximatePlan(h)
	known.NightReserved = true
	known.NightDeadline = time.Now().Add(time.Minute)
	id := h.ID() + approximateSuffix
	raw, _ := json.Marshal(known)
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
	restart, e := NewService(dir, Cities["spb"], studio, 10)
	if e != nil {
		t.Fatal(e)
	}
	restart.SetApproximateEnabled(true)
	restart.Resume(func(string, string, string) (houses.House, bool) { panic("approx resume uses exact stored plan") })
	waitApprox(t, restart, h, Failed)
	if studio.calls.Load() != 1 {
		t.Fatal("night replay")
	}
}

func TestApproximateQueuedNonNightResumeWithStoredPlan(t *testing.T) {
	studio := &approximateStudio{}
	dir := t.TempDir()
	s, e := NewService(dir, Cities["spb"], studio, 10)
	if e != nil {
		t.Fatal(e)
	}
	h := approxHouse("samui")
	known, _ := approximatePlan(h)
	id := h.ID() + approximateSuffix
	raw, _ := json.Marshal(known)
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
	restart, e := NewService(dir, Cities["spb"], studio, 10)
	if e != nil {
		t.Fatal(e)
	}
	restart.SetApproximateEnabled(true)
	restart.Resume(func(string, string, string) (houses.House, bool) { panic("exact plan should be used") })
	waitApprox(t, restart, h, Ready)
	if studio.calls.Load() != 1 {
		t.Fatal(studio.calls.Load())
	}
}

func TestApproximateRejectsPlaceholderVisualFacts(t *testing.T) {
	for _, v := range []string{"-", "не определён", "не выявлен", "n/a", "none", "нет", "нет данных", "без стиля", "no data", "not known", "2000"} {
		if approximateValue(v) {
			t.Errorf("placeholder accepted %q", v)
		}
	}
}

func TestApproximateOrdinaryAvailableAfterNightDeadline(t *testing.T) {
	studio := &approximateStudio{}
	s, e := NewService(t.TempDir(), Cities["spb"], studio, 10)
	if e != nil {
		t.Fatal(e)
	}
	s.SetApproximateEnabled(true)
	h := approxHouse("msk")
	s.SetApproximateReservation(func(string, string, string) error { panic("expired reserve") }, func(string, string, string, bool) { panic("expired finish") }, time.Now().Add(-time.Minute))
	if p, _ := s.StartApproximateNight(h, "owner", true); p.Status != Limited {
		t.Fatal(p)
	}
	if p, e := s.StartApproximate(h, "owner", true); p.Status != Drawing || e != nil {
		t.Fatal(p, e)
	}
	waitApprox(t, s, h, Ready)
	if studio.calls.Load() != 1 {
		t.Fatal(studio.calls.Load())
	}
}
