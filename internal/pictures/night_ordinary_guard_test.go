package pictures

import (
	"encoding/json"
	"os"
	"reflect"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestNightOrdinaryServiceAdmissionAndResume(t *testing.T) {
	t.Setenv("MAP_NIGHT_EXPERIMENT_ENABLED", "true")
	dir := t.TempDir()
	studio := &approximateStudio{} // no vision/research implementations; only fake paint
	s, e := NewService(dir, Cities["spb"], studio, 20)
	if e != nil {
		t.Fatal(e)
	}
	now := citymap.NightExperimentDeadline().Add(-time.Second)
	s.now = func() time.Time { return now }
	s.SetApproximateEnabled(true)
	h := approxHouse("samui")
	ordinary := houses.House{Address: "Unstarted ordinary building"}
	for _, start := range []func() (Picture, error){
		func() (Picture, error) { return s.Start(ordinary, "owner", true) },
		func() (Picture, error) { return s.StartPair(ordinary, "visitor", false) },
		func() (Picture, error) { return s.StartBeta(ordinary, "owner", true) },
		func() (Picture, error) { return s.StartApproximate(h, "owner", true) },
		func() (Picture, error) { return s.StartApproximate(h, "visitor", false) },
	} {
		p, err := start()
		if err != nil || p.Status != Limited {
			t.Fatal("ordinary direct service bypass", p, err)
		}
	}
	purpose, err := NewPurposeService(s, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, status, err := purpose.Start(ordinary, true); err != nil || status != Limited {
		t.Fatal("legacy purpose service bypass", status, err)
	}
	biographer, err := NewBiographer(s, 10)
	if err != nil {
		t.Fatal(err)
	}
	if _, status, err := biographer.Start("Сюзор П. Ю.", []houses.House{ordinary}, true); err != nil || status != Limited {
		t.Fatal("biography service bypass", status, err)
	}
	if s.started != 0 || len(s.queue.Tries) != 0 || studio.calls.Load() != 0 {
		t.Fatal("guard consumed or queued work")
	}
	// Previously accepted, ordinary approximate job with immutable source
	// plan. Also retain a queued classic and beta, and an in-flight unknown.
	known, _ := approximatePlan(h)
	id := h.ID() + approximateSuffix
	raw, _ := json.Marshal(known)
	if err = writeDurable(s.path(id, ".json"), raw); err != nil {
		t.Fatal(err)
	}
	classic := ordinary.ID()
	beta := classic + betaSuffix
	unknown := houses.House{Address: "Interrupted ordinary building"}
	unknownID := unknown.ID()
	s.queue.Tries[id], s.queue.Tries[classic], s.queue.Tries[beta], s.queue.Tries[unknownID] = 1, 1, 1, 1
	s.queue.InFlight[unknownID] = Painting
	s.putApproximate("owner", h)
	s.put("owner", ordinary)
	if e = s.saveQueue(); e != nil {
		t.Fatal(e)
	}
	find := func(key, _, _ string) (houses.House, bool) {
		if key == classic {
			return ordinary, true
		}
		return unknown, key == unknownID
	}
	s.Resume(find)
	if studio.calls.Load() != 0 || s.started != 0 || len(s.drawing) != 0 || s.queue.Tries[id] != 1 || s.queue.Tries[classic] != 1 || s.queue.Tries[beta] != 1 || s.queue.Tries[unknownID] != 0 {
		t.Fatal("resumed during night or changed pending tries", s.queue.Tries, s.drawing)
	}
	if p, _ := s.Look(ordinary); p.Status != Drawing || p.Stage != Queued {
		t.Fatal("held classic status", p)
	}
	if p, _ := s.LookBeta(ordinary); p.Status != Drawing || p.Stage != Queued {
		t.Fatal("held beta status", p)
	}
	if p, _ := s.LookApproximate(h); p.Status != Drawing || p.Stage != Queued {
		t.Fatal("held approximate status", p)
	}
	if p, _ := s.Look(unknown); p.Status != Failed {
		t.Fatal("unknown replay", p)
	}
	order, err := s.Orders("owner")
	if err != nil || len(order) != 2 {
		t.Fatal(order, err)
	}
	for _, o := range order {
		if o.Status != Drawing {
			t.Fatal("held user order lost", o)
		}
	}
	saved, err := os.ReadFile(s.queueFile())
	if err != nil {
		t.Fatal(err)
	}
	s.Resume(find)
	again, err := os.ReadFile(s.queueFile())
	if err != nil || !reflect.DeepEqual(saved, again) || studio.calls.Load() != 0 {
		t.Fatal("repeat resume changed durable pending state", err)
	}
	// In this mock only resume the accepted approximate plan; the two
	// ordinary classic variants remain queued and are never sent to Studio.
	s.SetBetaEnabled(false)
	delete(s.queue.Tries, classic)
	delete(s.pausedOrdinary, classic)
	delete(s.queue.Tries, beta)
	delete(s.pausedOrdinary, beta)
	now = citymap.NightExperimentDeadline()
	s.Resume(find)
	waitApprox(t, s, h, Ready)
	if studio.calls.Load() != 1 || s.started != 0 {
		t.Fatal("previously accepted safe plan didn't resume exactly once", studio.calls.Load(), s.started)
	}
}
