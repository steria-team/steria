package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestPhoto(test *testing.T) {
	var requests, busy atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		if request.Header.Get("User-Agent") != photoUserAgent {
			test.Errorf("unexpected User-Agent %q", request.Header.Get("User-Agent"))
		}
		switch {
		case request.URL.Path == "/page":
			writer.Header().Set("Content-Type", "text/html")
		case request.URL.Path == "/busy" && busy.Add(1) == 1:
			writer.Header().Set("Retry-After", "1")
			writer.WriteHeader(http.StatusTooManyRequests)
			return
		case request.URL.Path == "/gone":
			writer.WriteHeader(http.StatusNotFound)
			return
		default:
			writer.Header().Set("Content-Type", "image/jpeg")
		}
		writer.Write([]byte(strings.Repeat("x", 60)))
	}))
	defer source.Close()

	proxy := newPhotoProxy(func(id string) (*houses.Photo, bool) {
		return &houses.Photo{ID: id, Source: source.URL + "/" + id}, id != "unknown"
	})
	proxy.limit = 100
	mux := http.NewServeMux()
	mux.Handle("GET /v1/photo/{id}", proxy)
	get := func(id string, status int) *httptest.ResponseRecorder {
		response := request(mux, "GET", "/v1/photo/"+id, "")
		if response.Code != status {
			test.Errorf("%s: expected status %d, got %d", id, status, response.Code)
		}
		return response
	}

	// Many visitors at once, one request to the source.
	var visitors sync.WaitGroup
	for range 10 {
		visitors.Go(func() { get("a", 200) })
	}
	visitors.Wait()
	response := get("a", 200)
	if requests.Load() != 1 || response.Body.Len() != 60 || response.Header().Get("Content-Type") != "image/jpeg" {
		test.Errorf("%d requests, answer %v", requests.Load(), response.Header())
	}

	// There is only room for one photo of this size.
	get("b", 200)
	get("a", 200)
	if requests.Load() != 3 || len(proxy.files) != 1 || proxy.size != 60 {
		test.Errorf("%d requests, %d files, %d bytes", requests.Load(), len(proxy.files), proxy.size)
	}

	get("busy", 200)
	get("unknown", 404)
	get("page", 502)
	if response := get("gone", 502); response.Header().Get("Cache-Control") != "no-store" {
		test.Error("a failure must not be cached")
	}
}

func TestReviewedDatedPhotoProxyContentPin(t *testing.T) {
	var calls atomic.Int32
	source := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "image/jpeg")
		w.Write([]byte("reviewed original"))
	}))
	defer source.Close()
	digest := sha256.Sum256([]byte("reviewed original"))
	current := hex.EncodeToString(digest[:])
	photo := &houses.Photo{ID: "msk-0123456789abcdef", Source: source.URL, SourceSHA256: current, Usage: houses.PhotoDisplayOnly}
	proxy := newPhotoProxy(func(id string) (*houses.Photo, bool) { return photo, true })
	mux := http.NewServeMux()
	mux.Handle("GET /v1/photo/{id}", proxy)
	if r := request(mux, "GET", "/v1/photo/"+photo.ID, ""); r.Code != 200 || r.Body.String() != "reviewed original" {
		t.Fatal(r.Code, r.Body)
	}
	changed := *photo
	changed.SourceSHA256 = strings.Repeat("0", 64)
	photo = &changed
	if r := request(mux, "GET", "/v1/photo/"+photo.ID, ""); r.Code != 502 || r.Header().Get("Cache-Control") != "no-store" || calls.Load() != 2 {
		t.Fatal(r.Code, r.Body, calls.Load())
	}
}
