package pictures

import (
	"errors"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func TestQueue(test *testing.T) {
	dir := test.TempDir()
	studio := &fakeStudio{researched: `{"confidence":"high","scene":"Пять этажей","unique":"эркер"}`, better: `{"unique":"Эркер","scene":"Эркер"}`}
	clock := time.Now()
	create := func() *Service {
		service, err := NewService(dir, Cities["spb"], studio, 1)
		if err != nil {
			test.Fatal(err)
		}
		service.load, service.now = loadAll, func() time.Time { return clock }
		return service
	}
	a, b, lost := houses.House{Address: "a"}, houses.House{Address: "b"}, houses.House{Address: "lost"}
	find := func(id string) (houses.House, bool) {
		for _, house := range []houses.House{a, b} {
			if house.ID() == id {
				return house, true
			}
		}
		return houses.House{}, false
	}
	statuses := func(service *Service, user string, want ...Status) {
		test.Helper()
		orders, err := service.Orders(user)
		if err != nil || len(orders) != len(want) {
			test.Fatalf("%s: got %+v, %v", user, orders, err)
		}
		for i, order := range orders {
			if order.Status != want[i] {
				test.Errorf("%s: %+v, want the status %d", user, order, want[i])
			}
		}
	}

	// The server stops while the painter works, after the house was studied.
	service := create()
	service.put("u", a.ID())
	service.put("w", b.ID())
	service.queue.Tries = map[string]int{a.ID(): 1, b.ID(): maxTries, lost.ID(): 1}
	if err := errors.Join(service.saveQueue(), service.remember(a.ID(), &record{Address: "a", Facts: Facts{Confidence: High}, Prompt: "p"})); err != nil {
		test.Fatal(err)
	}

	service = create()
	service.slots <- struct{}{}
	service.slots <- struct{}{}
	service.Resume(find)
	statuses(service, "u", Drawing)
	// Too many attempts: it may be what stops the server.
	statuses(service, "w", Failed)
	statuses(service, "stranger")
	if tries := service.queue.Tries; len(tries) != 1 || tries[a.ID()] != 2 {
		test.Errorf("unexpected attempts %v", tries)
	}
	// Somebody else opens the same house, twice.
	for range 2 {
		if err := service.Follow(a, "w"); err != nil {
			test.Fatal(err)
		}
	}
	statuses(service, "w", Drawing, Failed)
	<-service.slots
	<-service.slots
	if picture := wait(test, service, a); picture.Status != Ready {
		test.Fatalf("status %d", picture.Status)
	}
	if studio.calls["research"] != 0 || studio.calls["paint"] != 1 || service.started != 0 {
		test.Errorf("paid again: calls %v, %d counted", studio.calls, service.started)
	}
	// A finished drawing is not followed, but it stays in the lists.
	if err := service.Follow(a, "late"); err != nil {
		test.Fatal(err)
	}
	statuses(service, "late")

	service = create()
	service.Resume(find)
	statuses(service, "u", Ready)
	statuses(service, "w", Ready, Failed)
	if studio.calls["paint"] != 1 || len(service.queue.Tries) != 0 {
		test.Errorf("a finished drawing is drawn again: %v, %v", studio.calls, service.queue.Tries)
	}

	// Old entries leave the list when a new one comes.
	clock = clock.Add(orderLife + time.Hour)
	if picture := wait(test, service, b); picture.Status != Ready {
		test.Fatalf("status %d", picture.Status)
	}
	statuses(service, "u", Ready)
	statuses(service, "w")

	if _, err := service.Reset(); err != nil {
		test.Fatal(err)
	}
	statuses(service, "u")
	statuses(create(), "u")
}
