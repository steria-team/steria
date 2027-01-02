package birds

import (
	"context"
	"errors"
	"log"
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type workerLog struct{ events chan string }

func (w workerLog) Write(p []byte) (int, error) {
	select {
	case w.events <- string(p):
	default:
	}
	return len(p), nil
}

func awaitWorkerLog(t *testing.T, log workerLog, want string) {
	t.Helper()
	deadline := time.After(2 * time.Second)
	for {
		select {
		case line := <-log.events:
			if strings.Contains(line, want) {
				return
			}
		case <-deadline:
			t.Fatalf("did not observe %q", want)
		}
	}
}

func TestWorkerWaitsForHandoffAndFlushes(t *testing.T) {
	s, _ := testGuide(t)
	external, err := lockBirdSync(filepath.Join(s.dir, ".sync.lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer external.Close()
	if err := s.set(false); err != nil {
		t.Fatal(err)
	}
	capture := workerLog{events: make(chan string, 32)}
	oldLog := log.Writer()
	log.SetOutput(capture)
	defer log.SetOutput(oldLog)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.run(ctx, 5*time.Millisecond) }()
	defer func() { cancel(); <-done }()
	awaitWorkerLog(t, capture, "waiting for exclusive")
	_ = external.Close()
	awaitWorkerLog(t, capture, "acquired exclusive")
	// Settings disabled, so no provider calls, but the lease holder must
	// still checkpoint its aggregate statistics on the ticker.
	s.stats.record("ebird", "list", 200, time.Second, false, 1)
	d := time.Now().Add(2 * time.Second)
	for time.Now().Before(d) {
		if got, err := read[map[int64]map[string]counter](s.dir, "stats"); err == nil && len(got) == 1 {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatal("lease owner did not flush aggregate statistics")
}

func TestFailedWorkerSyncStopsOnCancellation(t *testing.T) {
	s, _ := testGuide(t)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	s.api.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		cancel()
		return tripResponse(400, ""), nil
	})
	s.syncLoop(ctx, make(chan []taxon, 3))
	if ctx.Err() == nil {
		t.Fatal("did not stop on provider failure")
	}
	s.api.gate <- struct{}{}
	// The cancelled context cannot win admission while another call holds
	// the only slot; no upstream access takes place.
	if err := s.api.get(ctx, "list", "product/spplist/TH", nil, &[]string{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	<-s.api.gate
	s.api.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) { return tripResponse(400, ""), nil })
	if _, err := s.regionCodes(t.Context()); err == nil {
		t.Fatal("region provider error lost")
	}
}

func TestWorkerReportsProgressAfterBatch(t *testing.T) {
	s, _ := testGuide(t)
	now := time.Now()
	taxonRow := taxon{Code: "comkin1", Scientific: fixtureMediaSci}
	s.assets[taxonRow.Code] = asset{Scientific: fixtureMediaSci, Checked: now}
	if err := save(s.dir, "list_"+home, snapshot[[]string]{Data: []string{taxonRow.Code}, At: now}); err != nil {
		t.Fatal(err)
	}
	if err := save(s.dir, "taxonomy", snapshot[taxonomy]{Data: taxonomy{Species: map[string]taxon{taxonRow.Code: taxonRow}}, At: now}); err != nil {
		t.Fatal(err)
	}
	capture := workerLog{events: make(chan string, 32)}
	oldLog := log.Writer()
	log.SetOutput(capture)
	defer log.SetOutput(oldLog)
	jobs := make([]taxon, 25)
	for i := range jobs {
		jobs[i] = taxonRow
	}
	queue := make(chan []taxon, 1)
	queue <- jobs
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { defer close(done); s.assetsLoop(ctx, queue) }()
	defer func() { cancel(); <-done }()
	awaitWorkerLog(t, capture, "birds catalogue region=TH-84") // 25 completed
	awaitWorkerLog(t, capture, "birds catalogue region=TH-84") // batch completion
}
