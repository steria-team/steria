package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"github.com/steria-team/steria/internal/houses"
	"image"
	"image/jpeg"
	"io"
	"net/http"
	"testing"
	"time"
)

type localCuratedTransport func(*http.Request) (*http.Response, error)

func (f localCuratedTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestPrivateCuratedPhotoCacheReuseAndNoBlockedReplay(t *testing.T) {
	var b bytes.Buffer
	if e := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); e != nil {
		t.Fatal(e)
	}
	raw := b.Bytes()
	sum := sha256.Sum256(raw)
	p := &houses.Photo{ID: "msk-0123456789abcdef", Source: "https://upload.wikimedia.org/wikipedia/commons/a/a1/Fixture.jpg", SourceBytes: len(raw), SourceSHA256: hex.EncodeToString(sum[:]), Usage: houses.PhotoDisplayOnly}
	dir := t.TempDir()
	calls := 0
	create := func() *photoProxy {
		x := newPhotoProxy(nil)
		x.curatedDir = dir
		x.client = &http.Client{Transport: localCuratedTransport(func(r *http.Request) (*http.Response, error) {
			calls++
			return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": []string{"image/jpeg"}}, Body: io.NopCloser(bytes.NewReader(raw)), Request: r}, nil
		})}
		return x
	}
	x := create()
	f, e := x.fetchCurated(context.Background(), p)
	if e != nil || !bytes.Equal(f.body, raw) || calls != 1 {
		t.Fatal(e, calls)
	}
	x = create()
	f, e = x.fetchCurated(context.Background(), p)
	if e != nil || !bytes.Equal(f.body, raw) || calls != 1 {
		t.Fatal("refetched verified", e, calls)
	}
	y := *p
	y.SourceSHA256 = "abcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcdefabcd"
	x = create()
	if _, e = x.fetchCurated(context.Background(), &y); e == nil || calls != 2 {
		t.Fatal(e, calls)
	}
	x = create()
	if _, e = x.fetchCurated(context.Background(), &y); e == nil || calls != 2 {
		t.Fatal("replayed mismatched source", e, calls)
	}
	x.curatedDir = ""
	if _, e = x.fetchCurated(context.Background(), p); e == nil || calls != 2 {
		t.Fatal("private gate bypass", e, calls)
	}
}
func TestCuratedPolicyRefusalPausesOtherPinsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	n := 0
	create := func() *photoProxy {
		p := newPhotoProxy(nil)
		p.curatedDir = dir
		p.client = &http.Client{Transport: localCuratedTransport(func(r *http.Request) (*http.Response, error) {
			n++
			return &http.Response{StatusCode: 429, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
		})}
		return p
	}
	a := &houses.Photo{ID: "msk-0123456789abcdef", Source: "https://upload.wikimedia.org/wikipedia/commons/a/a1/Fixture.jpg", SourceBytes: 100, SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Usage: houses.PhotoDisplayOnly}
	if _, e := create().fetchCurated(context.Background(), a); e == nil || n != 1 {
		t.Fatal(e, n)
	}
	b := *a
	b.SourceSHA256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, e := create().fetchCurated(context.Background(), &b); e == nil || n != 1 {
		t.Fatal("second dispatch after refusal", e, n)
	}
}

func TestCuratedCrossProcessLockRefusalCircuit(t *testing.T) {
	dir := t.TempDir()
	started := make(chan struct{})
	release := make(chan struct{})
	otherCall := make(chan struct{}, 1)
	first := newPhotoProxy(nil)
	first.curatedDir = dir
	first.client = &http.Client{Transport: localCuratedTransport(func(r *http.Request) (*http.Response, error) {
		close(started)
		<-release
		return &http.Response{StatusCode: 429, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(nil)), Request: r}, nil
	})}
	second := newPhotoProxy(nil)
	second.curatedDir = dir
	second.client = &http.Client{Transport: localCuratedTransport(func(r *http.Request) (*http.Response, error) {
		otherCall <- struct{}{}
		return nil, io.ErrUnexpectedEOF
	})}
	a := &houses.Photo{ID: "msk-0123456789abcdef", Source: "https://upload.wikimedia.org/wikipedia/commons/a/a1/Fixture.jpg", SourceBytes: 100, SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Usage: houses.PhotoDisplayOnly}
	b := *a
	b.SourceSHA256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	done := make(chan error, 2)
	go func() { _, e := first.fetchCurated(context.Background(), a); done <- e }()
	<-started
	go func() { _, e := second.fetchCurated(context.Background(), &b); done <- e }()
	select {
	case <-otherCall:
		t.Fatal("parallel curated physical source dispatch")
	case <-time.After(100 * time.Millisecond):
	}
	close(release)
	for i := 0; i < 2; i++ {
		select {
		case e := <-done:
			if e == nil {
				t.Fatal("expected refusal/circuit")
			}
		case <-time.After(2 * time.Second):
			t.Fatal("curated source lock did not settle")
		}
	}
	select {
	case <-otherCall:
		t.Fatal("new dispatch after refusal")
	default:
	}
}

func TestCuratedUnknownSourceStopsNewPinsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	n := 0
	create := func() *photoProxy {
		p := newPhotoProxy(nil)
		p.curatedDir = dir
		p.client = &http.Client{Transport: localCuratedTransport(func(r *http.Request) (*http.Response, error) { n++; return nil, io.ErrUnexpectedEOF })}
		return p
	}
	a := &houses.Photo{ID: "msk-0123456789abcdef", Source: "https://upload.wikimedia.org/wikipedia/commons/a/a1/Fixture.jpg", SourceBytes: 100, SourceSHA256: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Usage: houses.PhotoDisplayOnly}
	if _, e := create().fetchCurated(context.Background(), a); e == nil || n != 1 {
		t.Fatal(e, n)
	}
	b := *a
	b.SourceSHA256 = "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	if _, e := create().fetchCurated(context.Background(), &b); e == nil || n != 1 {
		t.Fatal("unknown source continued after restart", e, n)
	}
}

func TestCuratedDefaultOnlyPrivateWithDurabilityAndEmergency(t *testing.T) {
	t.Setenv("MAP_CURATED_LANDMARK_PHOTOS_ENABLED", "false") // retained staged value
	t.Setenv("OWNER_ONLY_ENABLED", "false")                  // old compatibility flag is ignored
	for _, tc := range []struct {
		name, ownerEmergency, curatedEmergency, storage string
		want                                            bool
	}{
		{"private default", "", "", "/unused/fixture", true},
		{"private emergency", "true", "", "/unused/fixture", false},
		{"curated emergency", "", "true", "/unused/fixture", false},
		{"no durable dir", "", "", "", false},
		{"only exact true", "TRUE", "1", "/unused/fixture", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("OWNER_ONLY_EMERGENCY_OFF", tc.ownerEmergency)
			t.Setenv("CURATED_LANDMARKS_EMERGENCY_OFF", tc.curatedEmergency)
			t.Setenv("MAP_RESEARCH_DIR", tc.storage)
			if got := CuratedLandmarksConfigured(); got != tc.want {
				t.Fatalf("configured=%v want %v", got, tc.want)
			}
			if got := curatedPhotoCacheDir(); (got != "") != tc.want {
				t.Fatalf("metadata/cache gate mismatch %q", got)
			}
			// Creating proxy must not touch file system or dispatch transport.
			proxy := newPhotoProxy(nil)
			if (proxy.curatedDir != "") != tc.want {
				t.Fatal("proxy gate mismatch")
			}
		})
	}
}
