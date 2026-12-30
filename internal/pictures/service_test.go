package pictures

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// wait returns the picture after drawing it, if it can be drawn.
func wait(test *testing.T, service *Service, house houses.House) Picture {
	test.Helper()
	for range 500 {
		picture, err := service.Start(house, "u", false)
		if err != nil {
			test.Fatal(err)
		}
		if picture.Status != Drawing {
			return picture
		}
		if picture.Stage == "" {
			test.Fatal("a drawing without a stage")
		}
		time.Sleep(2 * time.Millisecond)
	}
	test.Fatal("the drawing does not end")
	return Picture{}
}

func TestService(test *testing.T) {
	dir := test.TempDir()
	studio := &fakeStudio{
		found:   []WebPhoto{{Image: "1", Page: "p1"}},
		studied: `{"confidence":"high","photos":[1],"scene":"Пять этажей","unique":"эркер"}`,
		better:  `{"unique":"Круглый эркер","scene":"Эркер на пять этажей"}`, paintErr: errors.New("busy"),
	}
	create := func() *Service {
		service, err := NewService(dir, Cities["spb"], studio, 3)
		if err != nil {
			test.Fatal(err)
		}
		service.load = loadAll
		return service
	}
	service := create()
	clock := time.Now()
	service.now = func() time.Time { return clock }
	house := func(address string) houses.House { return houses.House{Address: address} }

	if picture, err := service.Look(house("a")); picture.Status != Absent || err != nil || len(studio.calls) != 0 {
		test.Errorf("a look: status %d, %v, calls %v", picture.Status, err, studio.calls)
	}

	// A failure is not repeated at once, and the photos are studied and reviewed once.
	if picture := wait(test, service, house("a")); picture.Status != Failed || studio.calls["paint"] != 1 {
		test.Fatalf("status %d, calls %v", picture.Status, studio.calls)
	}
	if story, err := service.Story(house("a")); story != nil || err != nil {
		test.Errorf("a story without a drawing: %v, %v", story, err)
	}
	studio.paintErr = nil
	clock = clock.Add(retryAfter)
	picture := wait(test, service, house("a"))
	if picture.Status != Ready || !bytes.HasPrefix(picture.File, []byte("\xff\xd8\xff")) || studio.calls["study"] != 2 {
		test.Fatalf("status %d, calls %v", picture.Status, studio.calls)
	}
	if picture, err := service.Look(house("a")); picture.Status != Ready || err != nil {
		test.Errorf("a look: status %d, %v", picture.Status, err)
	}
	story, err := service.Story(house("a"))
	if err != nil || story == nil || story.Unique != "Круглый эркер" || story.Photos != 1 ||
		story.Prompt != paintPrompt(Cities["spb"], building, "Эркер на пять этажей") {
		test.Errorf("unexpected story %+v, %v", story, err)
	}

	// The third and last drawing of the day.
	studio.studied, studio.researched = "", `{"confidence":"none"}`
	if picture := wait(test, service, house("b")); picture.Status != Unknown || studio.calls["paint"] != 2 {
		test.Errorf("status %d, calls %v", picture.Status, studio.calls)
	}
	limited := func(service *Service, when string) {
		test.Helper()
		if picture := wait(test, service, house("c")); picture.Status != Limited {
			test.Errorf("%s: status %d, want the limit", when, picture.Status)
		}
	}
	limited(service, "after three drawings")
	if picture, err := service.Start(house("owner"), "u", true); picture.Status != Drawing || err != nil {
		test.Errorf("without limits: status %d, %v", picture.Status, err)
	}
	wait(test, service, house("owner"))
	if service.started != 3 {
		test.Errorf("a drawing without limits was counted: %d", service.started)
	}
	service = create()
	service.now = func() time.Time { return clock }
	limited(service, "after a restart")
	if picture := wait(test, service, house("a")); picture.Status != Ready {
		test.Errorf("after a restart a finished picture has status %d", picture.Status)
	}

	// A reset removes the drawings but does not allow more of them.
	if removed, err := service.Reset(); removed != 1 || err != nil {
		test.Errorf("%d removed, %v", removed, err)
	}
	limited(service, "after a reset")
	service = create()
	service.now = func() time.Time { return clock }
	limited(service, "after a reset and a restart")
	if story, _ := service.Story(house("a")); story != nil {
		test.Error("the story outlived the reset")
	}

	// Neither a restart nor a reset changes the statistics.
	stats := service.Stats(true)
	if stats.Drawn != 1 || stats.Failed != 1 || stats.DrawnToday != 1 || stats.LeftToday != 0 || stats.PerDay != 3 {
		test.Errorf("unexpected statistics %+v", stats)
	}
	if costs := stats.Costs; costs.Spent <= paintCost || costs.Since == "" ||
		len(costs.Notes) == 0 || costs.Notes[len(costs.Notes)-1].Problems[0] != "painting: other" {
		test.Errorf("unexpected costs %+v", costs)
	}
	if service.Stats(false).Costs != nil {
		test.Error("everyone sees the costs")
	}

	// A new day.
	clock = clock.Add(24 * time.Hour)
	if picture := wait(test, service, house("c")); picture.Status != Unknown {
		test.Errorf("status %d on the next day", picture.Status)
	}
	if stats := service.Stats(false); stats.Drawn != 1 || stats.DrawnToday != 0 || stats.LeftToday != 2 {
		test.Errorf("statistics of the next day: %+v", stats)
	}
}

func TestServiceNeedsFolder(test *testing.T) {
	if _, err := NewService(test.TempDir()+"/missing", Cities["spb"], nil, 1); err == nil {
		test.Error("no error for a folder that cannot be written to")
	}
}

func TestServiceWhenThePainterRefuses(test *testing.T) {
	for _, item := range []struct {
		name, softer, scene, unique string
		refuse                      []string
		paints                      int
	}{
		{"softer words help", `{"scene":"Купол на башне"}`, "Купол на башне", "купол", []string{"Крест"}, 2},
		{"twice", `{"scene":"Купол на башне"}`, building.plain, "", []string{"Крест", "Купол"}, 3},
		{"no softer words", "не могу", building.plain, "", []string{"Крест"}, 2},
	} {
		test.Run(item.name, func(test *testing.T) {
			studio := &fakeStudio{
				found:   []WebPhoto{{Image: "1", Page: "p1"}},
				studied: `{"confidence":"high","photos":[1],"scene":"Крест на башне","unique":"купол"}`,
				softer:  item.softer, refuse: item.refuse,
			}
			service, err := NewService(test.TempDir(), Cities["spb"], studio, 3)
			if err != nil {
				test.Fatal(err)
			}
			service.load = loadAll
			house := houses.House{Address: "a"}
			if picture := wait(test, service, house); picture.Status != Ready || len(studio.painted) != item.paints {
				test.Fatalf("status %d after %d attempts", picture.Status, len(studio.painted))
			}
			story, err := service.Story(house)
			if err != nil || story.Unique != item.unique || story.Prompt != paintPrompt(Cities["spb"], building, item.scene) {
				test.Errorf("unexpected story %+v, %v", story, err)
			}
			if notes := service.Stats(true).Costs.Notes; len(notes) != 1 || !strings.Contains(strings.Join(notes[0].Problems, "\n"), "painting: refused") || strings.Contains(strings.Join(notes[0].Problems, "\n"), "Крест на башне") {
				test.Errorf("the owner must see a refusal category without the raw prompt: %+v", notes)
			}
		})
	}
}

// A generic provider 400 is not evidence of moderation or of a malformed
// local prompt. Neither a new paid request nor a substitute drawing is safe.
func TestClassicProvider400DoesNotRedraw(t *testing.T) {
	for _, code := range []string{"invalid_request_error", "content_filter"} {
		t.Run(code, func(t *testing.T) {
			err := error(&statusError{code: 400, providerCode: code, operation: "paint"})
			if code == "content_filter" {
				err = errors.Join(errProviderFiltered, err)
			}
			studio := &fakeStudio{
				found:    []WebPhoto{{Image: "1", Page: "p1"}},
				studied:  `{"confidence":"high","photos":[1],"scene":"Кирпичная башня","unique":"Башня"}`,
				better:   `{"scene":"Кирпичная башня","unique":"Башня"}`,
				paintErr: err,
			}
			service, err := NewService(t.TempDir(), Cities["spb"], studio, 3)
			if err != nil {
				t.Fatal(err)
			}
			service.load = loadAll
			house := houses.House{Address: "legacy"}
			if picture := wait(t, service, house); picture.Status != Failed || studio.calls["paint"] != 1 {
				t.Fatalf("HTTP 400 must stop after one paint: %+v (%v)", picture, studio.calls)
			}
			p := service.Problems(ProblemFilter{Status: "failed"})
			if len(p.Problems) != 1 || p.Problems[0].HTTPStatus != 400 || p.Problems[0].ProviderCode != code || p.Problems[0].PromptRunes <= 0 || p.Problems[0].PromptUTF8Bytes <= p.Problems[0].PromptRunes || p.Problems[0].PromptUTF16Units < p.Problems[0].PromptRunes {
				t.Fatalf("wrong diagnosis: %+v", p)
			}
		})
	}
}
