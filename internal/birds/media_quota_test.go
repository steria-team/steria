package birds

import (
	"bytes"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestMediaQuotaSurvivesRestartAndHandoff(t *testing.T) {
	s, env := testGuide(t)
	// Two reservations in the active rolling hour are checkpointed before
	// reading their bodies. A new process cannot restart the allowance.
	if !s.media.budget(inatHourlyBytes-1) || !s.media.budget(1) || s.media.budget(1) {
		t.Fatal("incorrect hourly quota")
	}
	next := Open(env)
	if next.media.budget(1) || next.media.budget(-1) || next.media.budget(inatHourlyBytes+1) {
		t.Fatal("restart reset quota")
	}
	records, err := read[[]quotaReservation](s.dir, inatQuotaFile)
	if err != nil || len(records) == 0 || records[0].At.Location() != time.UTC {
		t.Fatal("missing persisted UTC reservations", err)
	}
	var total int64
	for _, record := range records {
		total += record.Bytes
	}
	if total != inatHourlyBytes {
		t.Fatal("invalid reservation total", total)
	}
	// Emulate earlier reservations in the day, but outside the rolling hour.
	previous := []quotaReservation{{At: time.Now().Add(-2 * time.Hour), Bytes: inatDailyBytes - inatHourlyBytes}, {At: time.Now().Add(-25 * time.Hour), Bytes: inatDailyBytes}}
	if err := save(s.dir, inatQuotaFile, previous); err != nil {
		t.Fatal(err)
	}
	next.media.loadQuota(s.dir)
	if len(next.media.costs) != 1 || !next.media.budget(inatHourlyBytes) || next.media.budget(1) || Open(env).media.budget(1) {
		t.Fatal("daily quota ignored after handoff")
	}
}

func TestMediaQuotaCorruptOrUnwritableFailsClosed(t *testing.T) {
	s, env := testGuide(t)
	path := filepath.Join(s.dir, inatQuotaFile+".json")
	for _, bad := range []string{"invalid", "null", `[{"At":"0001-01-01T00:00:00Z","Bytes":7}]`, `[{"At":"2027-01-02T10:00:00Z","Bytes":-1}]`} {
		if err := os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		next := Open(env)
		if !next.media.quotaUnreadable || next.media.budget(1) {
			t.Fatal("corrupt reservation ledger accepted")
		}
		content, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(content, []byte(bad)) {
			t.Fatal("corrupt ledger overwritten")
		}
	}
	s.media.quotaDir = filepath.Join(s.dir, "unavailable")
	if s.media.budget(1) {
		t.Fatal("could not reserve durably; bytes still admitted")
	}
}

type quotaBody struct{ reads int }

func (b *quotaBody) Read(p []byte) (int, error) { b.reads++; return 0, io.EOF }
func (b *quotaBody) Close() error               { return nil }

func TestMediaQuotaBlocksBeforeReadingResponseBody(t *testing.T) {
	s, _ := testGuide(t)
	if !s.media.budget(inatHourlyBytes) {
		t.Fatal("could not fill fixture allowance")
	}
	body := &quotaBody{}
	s.media.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: body, ContentLength: 10, Header: http.Header{"Content-Type": {"image/jpeg"}}}, nil
	})
	if _, _, err := s.media.fetch(t.Context(), "inaturalist", "https://static.inaturalist.org/photos/123/medium.jpg", true); err == nil || body.reads != 0 {
		t.Fatal("response body read despite quota", err, body.reads)
	}
}

func TestMediaQuotaNoOpReservation(t *testing.T) {
	s, _ := testGuide(t)
	if !s.media.budget(0) || len(s.media.costs) != 0 {
		t.Fatal("zero bytes should not create a reservation")
	}
	// The stateless helper still obeys the window; real service Open always
	// supplies the persistent directory.
	m := MediaService{}
	if !m.budget(1) || len(m.costs) != 1 {
		t.Fatal("rolling budget unavailable")
	}
}
