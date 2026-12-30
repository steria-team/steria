package pictures

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
)

type fakePainter struct {
	calls int
	err   error
}

func (fake *fakePainter) Paint(context.Context, string) ([]byte, error) {
	fake.calls++
	if fake.err != nil {
		return nil, fake.err
	}
	var buffer bytes.Buffer
	err := png.Encode(&buffer, image.NewRGBA(image.Rect(0, 0, 8, 8)))
	return buffer.Bytes(), err
}

// wait returns the status after the drawing that Get may have started.
func wait(test *testing.T, service *Service, house houses.House) ([]byte, Status) {
	test.Helper()
	for range 500 {
		picture, status, err := service.Get(house)
		if err != nil {
			test.Fatal(err)
		}
		if status != Drawing {
			return picture, status
		}
		time.Sleep(2 * time.Millisecond)
	}
	test.Fatal("the drawing does not end")
	return nil, Failed
}

func TestService(test *testing.T) {
	dir := test.TempDir()
	researcher := &fakeResearcher{answer: `{"confidence":"medium","scene":"Пять этажей"}`}
	painter := &fakePainter{err: errors.New("busy")}
	create := func(perDay int) *Service {
		service, err := NewService(dir, Cities["spb"], researcher, painter, perDay)
		if err != nil {
			test.Fatal(err)
		}
		return service
	}
	service := create(3)
	clock := time.Now()
	service.now = func() time.Time { return clock }
	house := func(address string) houses.House { return houses.House{Address: address} }

	// A failure is not repeated at once, and the search is not paid for twice.
	if _, status := wait(test, service, house("a")); status != Failed || painter.calls != 1 {
		test.Fatalf("status %d after %d calls", status, painter.calls)
	}
	painter.err = nil
	researcher.err = errors.New("a second search")
	clock = clock.Add(retryAfter)
	picture, status := wait(test, service, house("a"))
	if status != Ready || !bytes.HasPrefix(picture, []byte("\xff\xd8\xff")) {
		test.Fatalf("status %d, picture %.10q", status, picture)
	}
	researcher.err = nil

	// The third and last drawing of the day.
	researcher.answer = `{"confidence":"none"}`
	if _, status := wait(test, service, house("b")); status != Unknown || painter.calls != 2 {
		test.Errorf("status %d after %d calls", status, painter.calls)
	}
	if _, status := wait(test, service, house("c")); status != Limited {
		test.Errorf("status %d, want the limit", status)
	}
	if _, status := wait(test, service, house("a")); status != Ready {
		test.Errorf("a finished picture has status %d", status)
	}

	// A new day.
	clock = clock.Add(24 * time.Hour)
	if _, status := wait(test, service, house("c")); status != Unknown {
		test.Errorf("status %d on the next day", status)
	}

	// After a restart: the pictures are there and the limit counts on.
	painted := painter.calls
	service = create(3)
	if _, status := wait(test, service, house("a")); status != Ready || painter.calls != painted {
		test.Errorf("status %d after a restart", status)
	}
	if _, status := wait(test, service, house("d")); status != Limited {
		test.Errorf("status %d, a restart must not lift the limit", status)
	}
}

func TestServiceNeedsFolder(test *testing.T) {
	if _, err := NewService(test.TempDir()+"/missing", Cities["spb"], nil, nil, 1); err == nil {
		test.Error("no error for a folder that cannot be written to")
	}
}
