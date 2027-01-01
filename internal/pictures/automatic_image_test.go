package pictures

import (
	"errors"
	"github.com/steria-team/steria/internal/houses"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type autoImageGuardFake struct {
	reserved atomic.Int32
	dispatch bool
	finished chan string
}

func (g *autoImageGuardFake) ReserveIntent(city, id, kind string, cost int, intent uint64) error {
	if intent == 0 || city == "" || id == "" || kind != "image" || cost != 3000 || g.reserved.Add(1) != 1 {
		return errors.New("blocked")
	}
	return nil
}
func (g *autoImageGuardFake) CanDispatch(city, id, kind string) bool { return g.dispatch }
func (g *autoImageGuardFake) Finish(city, id, kind, status string) error {
	g.finished <- status
	return nil
}
func autoImageHouse(city string) houses.House {
	h := houses.House{CityID: city, FeatureID: city + "-osm-way-123", Address: "PRIVATE ADDRESS must not be in prompt", ApproximateGeometry: "compact_outline", ApproximateFingerprint: strings.Repeat("a", 64), AutoApproximateEligible: true}
	if city == "spb" {
		h.FeatureID = ""
		h.ApproximateGeometry = "legacy_catalog"
		h.Address = "Невский проспект, 28"
	}
	return h
}
func TestAutomaticApproximateAllCitiesOnePaint(t *testing.T) {
	for _, city := range []string{"spb", "samui", "msk", "mytishchi", "bangkok", "nyc"} {
		t.Run(city, func(t *testing.T) {
			h := autoImageHouse(city)
			if city == "mytishchi" {
				h = autoImageHouse("msk")
				h.DistrictID = "mytishchi"
			}
			studio := &approximateStudio{prompt: make(chan string, 1), gate: make(chan struct{})}
			s, e := NewService(t.TempDir(), Cities["spb"], studio, 2)
			if e != nil {
				t.Fatal(e)
			}
			s.SetApproximateEnabled(true)
			g := &autoImageGuardFake{dispatch: true, finished: make(chan string, 1)}
			s.SetAutoAIGuard(g)
			withPhoto := h
			withPhoto.Photo = &houses.Photo{URL: "/v1/photo/existing"}
			if s.AutomaticApproximateStatus(withPhoto) != "cached" {
				t.Fatal("existing photo must suppress automatic drawing")
			}
			if p, _ := s.StartAutomaticApproximate(withPhoto, "owner", 1); p.Status != Unknown || g.reserved.Load() != 0 {
				t.Fatal("existing photo generated a drawing", p)
			}
			withoutGeometry := h
			withoutGeometry.ApproximateFingerprint = ""
			if p, _ := s.StartAutomaticApproximate(withoutGeometry, "owner", 1); p.Status != Unknown || g.reserved.Load() != 0 {
				t.Fatal("unproven geometry generated a drawing", p)
			}
			if p, _ := s.LookApproximate(h); p.Status != Absent || g.reserved.Load() != 0 {
				t.Fatal(p)
			}
			h.AutoApproximateEligible = false
			if p, _ := s.StartAutomaticApproximate(h, "owner", 1); p.Status != Unknown || g.reserved.Load() != 0 {
				t.Fatal(p)
			}
			h.AutoApproximateEligible = true
			if p, e := s.StartAutomaticApproximate(h, "owner", 1); p.Status != Drawing || e != nil {
				t.Fatal(p, e)
			}
			prompt := <-studio.prompt
			if strings.Contains(prompt, h.Address) || !strings.Contains(prompt, "не фото") || !strings.Contains(prompt, "фасада") {
				t.Fatal(prompt)
			}
			if p, _ := s.StartAutomaticApproximate(h, "owner", 1); p.Status != Drawing {
				t.Fatal(p)
			}
			close(studio.gate)
			waitApprox(t, s, h, Ready)
			select {
			case status := <-g.finished:
				if status != "completed" {
					t.Fatal(status)
				}
			case <-time.After(time.Second):
				t.Fatal("missing settlement")
			}
			if g.reserved.Load() != 1 || studio.calls.Load() != 1 {
				t.Fatal(g.reserved.Load(), studio.calls.Load())
			}
			story, e := s.StoryApproximate(h)
			if e != nil || story == nil || !story.GeometryOnly || story.Photos != 0 || len(story.SourceFacts) != 0 {
				t.Fatal(story, e)
			}
			if p, _ := s.StartAutomaticApproximate(h, "owner", 1); p.Status != Ready {
				t.Fatal(p)
			}
			h.ApproximateFingerprint = strings.Repeat("b", 64)
			if p, _ := s.LookApproximate(h); p.Status != Unknown {
				t.Fatal("wrong fingerprint", p)
			}
		})
	}
}
func TestAutomaticApproximateStoppedBeforeDispatch(t *testing.T) {
	for _, district := range []string{"", "mytishchi"} {
		t.Run("msk/"+district, func(t *testing.T) { testAutomaticApproximateStoppedBeforeDispatch(t, district) })
	}
}

func testAutomaticApproximateStoppedBeforeDispatch(t *testing.T, district string) {
	h := autoImageHouse("msk")
	h.DistrictID = district
	studio := &approximateStudio{}
	s, e := NewService(t.TempDir(), Cities["spb"], studio, 1)
	if e != nil {
		t.Fatal(e)
	}
	s.SetApproximateEnabled(true)
	g := &autoImageGuardFake{finished: make(chan string, 1)}
	s.SetAutoAIGuard(g)
	if p, _ := s.StartAutomaticApproximate(h, "owner", 1); p.Status != Drawing {
		t.Fatal(p)
	}
	waitApprox(t, s, h, Failed)
	select {
	case status := <-g.finished:
		if status != "unknown" {
			t.Fatal(status)
		}
	case <-time.After(time.Second):
		t.Fatal("no settlement")
	}
	s.now = func() time.Time { return time.Now().Add(24 * time.Hour) }
	if p, _ := s.StartApproximate(h, "owner", true); p.Status != Failed {
		t.Fatal("manual replay", p)
	}
	if studio.calls.Load() != 0 || g.reserved.Load() != 1 {
		t.Fatal("unexpected call")
	}
}
