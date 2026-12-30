package pictures

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

// wait returns the picture after drawing it, if it can be drawn.
func wait(test *testing.T, service *Service, house houses.House) Picture {
	test.Helper()
	for range 500 {
		picture, err := service.Start(house, false)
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

	// A failure is not repeated at once, and the photos are studied once.
	if picture := wait(test, service, house("a")); picture.Status != Failed || studio.calls["paint"] != 1 {
		test.Fatalf("status %d, calls %v", picture.Status, studio.calls)
	}
	if story, err := service.Story(house("a")); story != nil || err != nil {
		test.Errorf("a story without a drawing: %v, %v", story, err)
	}
	studio.paintErr = nil
	clock = clock.Add(retryAfter)
	picture := wait(test, service, house("a"))
	if picture.Status != Ready || !bytes.HasPrefix(picture.File, []byte("\xff\xd8\xff")) || studio.calls["study"] != 1 {
		test.Fatalf("status %d, calls %v", picture.Status, studio.calls)
	}
	if picture, err := service.Look(house("a")); picture.Status != Ready || err != nil {
		test.Errorf("a look: status %d, %v", picture.Status, err)
	}
	story, err := service.Story(house("a"))
	if err != nil || story == nil || story.Unique != "Круглый эркер" || story.Photos != 1 ||
		story.Prompt != paintPrompt(Cities["spb"], Facts{Scene: "Эркер на пять этажей"}) {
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
	if picture, err := service.Start(house("owner"), true); picture.Status != Drawing || err != nil {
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

	// A new day.
	clock = clock.Add(24 * time.Hour)
	if picture := wait(test, service, house("c")); picture.Status != Unknown {
		test.Errorf("status %d on the next day", picture.Status)
	}
}

func TestServiceNeedsFolder(test *testing.T) {
	if _, err := NewService(test.TempDir()+"/missing", Cities["spb"], nil, 1); err == nil {
		test.Error("no error for a folder that cannot be written to")
	}
}
