package pictures

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

func purposeService(test *testing.T, studio Studio, dir string, perDay int) *PurposeService {
	test.Helper()
	drawings, err := NewService(dir, Cities["spb"], studio, 5)
	if err != nil {
		test.Fatal(err)
	}
	service, err := NewPurposeService(drawings, perDay)
	if err != nil {
		test.Fatal(err)
	}
	service.mentions = func(_ context.Context, address, word string) bool {
		return !strings.Contains(address, "made-up") && word == "невский"
	}
	return service
}

func TestPurposeService(test *testing.T) {
	dir := test.TempDir()
	studio := &writer{
		answer: `{"now":"жилой дом с магазинами.","was":"неизвестно","pages":["https://a.example/made-up","https://a.example/1"]}`,
	}
	service := purposeService(test, studio, dir, 3)
	clock := time.Now()
	service.drawings.now = func() time.Time { return clock }
	house := func(number, name string) houses.House {
		return houses.House{Address: "Невский проспект, дом " + number, Name: name}
	}
	ask := func(service *PurposeService, house houses.House, unlimited bool) (*houses.Purpose, Status) {
		test.Helper()
		if _, status, err := service.Start(house, unlimited); err != nil {
			test.Fatal(err)
		} else if status == Limited {
			return nil, status
		}
		for range 500 {
			if found, status := service.Look(house); status != Drawing {
				return found, status
			}
			time.Sleep(time.Millisecond)
		}
		test.Fatal("still searching")
		return nil, Failed
	}

	// The name tells it, so nothing is spent.
	if found, status := ask(service, house("1", "Школа"), false); status != Ready || found.Now != "Школа" || found.AI || len(studio.asked) != 0 {
		test.Errorf("got %d, %+v, asked %d times", status, found, len(studio.asked))
	}
	rented := house("2", "Доходный дом Петрова")
	if found, status := service.Look(rented); status != Absent || found.Was != "Доходный дом" {
		test.Errorf("before the search: got %d, %+v", status, found)
	}
	check := func(when string, found *houses.Purpose, status Status) {
		test.Helper()
		if status != Ready || found.Now != "Жилой дом с магазинами" || found.Was != "Доходный дом" || !found.AI ||
			len(found.Sources) != 1 || found.Sources[0] != "https://a.example/1" {
			test.Errorf("%s: got %d, %+v", when, status, found)
		}
	}
	found, status := ask(service, rented, false)
	check("after the search", found, status)
	if len(studio.asked) != 1 || !strings.Contains(studio.asked[0], "Доходный дом Петрова") {
		test.Errorf("asked %q", studio.asked)
	}

	// Without a page that exists it is a guess.
	studio.answer = `{"now":"Школа","was":"","pages":["https://a.example/made-up"]}`
	if found, status := ask(service, house("3", ""), false); status != Unknown || found != nil {
		test.Errorf("a guess: got %d, %+v", status, found)
	}
	studio.err = errors.New("busy")
	if _, status := ask(service, house("4", ""), false); status != Failed {
		test.Errorf("got %d, want a failure", status)
	}
	if _, status, _ := service.Start(house("4", ""), false); status != Failed || len(studio.asked) != 3 {
		test.Errorf("a failure is repeated at once: %d", status)
	}
	if stats := service.drawings.Stats(true); stats.Failed != 0 || stats.Costs.Spent == 0 || len(stats.Costs.Notes) != 2 {
		test.Errorf("unexpected statistics %+v", stats.Costs)
	}

	// Kept after a restart and a reset of the drawings, together with the limit.
	studio.err = nil
	if _, err := service.drawings.Reset(); err != nil {
		test.Fatal(err)
	}
	service = purposeService(test, studio, dir, 3)
	service.drawings.now = func() time.Time { return clock }
	found, status = service.Look(rented)
	check("after a restart", found, status)
	if _, status := ask(service, house("5", ""), false); status != Limited {
		test.Errorf("got %d, want the limit", status)
	}
	if _, status := ask(service, house("5", ""), true); status != Unknown {
		test.Errorf("without a limit: got %d", status)
	}
	clock = clock.Add(unknownFor)
	if _, status := service.Look(house("3", "")); status != Absent {
		test.Errorf("after a long time: got %d", status)
	}
}

func TestTidyPurpose(test *testing.T) {
	for text, want := range map[string]string{
		" театр.": "Театр", "Неизвестно": "", "нет данных": "", "": "", "«Склад»": "Склад",
	} {
		if got := tidyPurpose(text); got != want {
			test.Errorf("%q: got %q, want %q", text, got, want)
		}
	}
	if got := tidyPurpose(strings.Repeat("жилой дом, ", 20)); len([]rune(got)) > maxPurpose {
		test.Errorf("too long: %q", got)
	}
}
