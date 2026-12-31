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
