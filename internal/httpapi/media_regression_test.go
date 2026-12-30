package httpapi

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type photoTransport func(*http.Request) (*http.Response, error)

func (f photoTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPhotoProxyRecoversAfterRejectedDownload(t *testing.T) {
	const id = "samui-fixture"
	const thumb = "/wikipedia/commons/thumb/f/f0/Fixture.jpg/"
	const recovered = thumb + "800px-Fixture.jpg"
	photo := &houses.Photo{ID: id, Source: "https://upload.wikimedia.org" + thumb + "960px-Fixture.jpg", Page: "https://commons.wikimedia.org/wiki/File:Fixture.jpg"}
	proxy := newPhotoProxy(func(key string) (*houses.Photo, bool) { return photo, key == id })
	mux := http.NewServeMux()
	mux.Handle("GET /v1/photo/{id}", proxy)
	get := func() *httptest.ResponseRecorder { return request(mux, "GET", "/v1/photo/"+id, "") }
	payload := bytes.Repeat([]byte{0x5a}, photoMaxBytes)
	var attempts atomic.Int32
	proxy.client.Transport = photoTransport(func(r *http.Request) (*http.Response, error) {
		resp := &http.Response{StatusCode: 200, Header: make(http.Header), Body: http.NoBody, Request: r}
		attempt := attempts.Add(1)
		if r.URL.Host != "upload.wikimedia.org" {
			return nil, errors.New("unexpected upstream host")
		}
		resp.Header.Set("Content-Type", "image/jpeg")
		switch attempt {
		case 1:
			resp.Body = io.NopCloser(io.MultiReader(bytes.NewReader(payload), strings.NewReader("x")))
		case 2:
			// A connection that breaks after sending part of the image.
			resp.Body = io.NopCloser(io.MultiReader(strings.NewReader("partial"), brokenPhotoStream{}))
		case 3:
			resp.StatusCode = 302
			resp.Header.Set("Location", "https://maintenance.example"+recovered)
		case 4:
			resp.StatusCode = 302
			resp.Header.Set("Location", "/thumb/recovered.jpg") // Outside Commons even on the allowed host.
		case 5:
			resp.StatusCode = 302
			resp.Header.Set("Location", recovered)
		default:
			if r.URL.Path != recovered {
				return nil, errors.New("unexpected download path")
			}
			resp.Body = io.NopCloser(bytes.NewReader(payload))
		}
		return resp, nil
	})
	for i := 1; i <= 4; i++ {
		r := get()
		checkAPIError(t, r, 502, "Could not load the photo")
		if r.Header().Get("Cache-Control") != "no-store" || attempts.Load() != int32(i) {
			t.Fatalf("failed attempt %d: %v, upstream calls %d", i, r.Header(), attempts.Load())
		}
	}
	for range 2 {
		r := get()
		if r.Code != 200 || !bytes.Equal(r.Body.Bytes(), payload) || r.Header().Get("Content-Length") != strconv.Itoa(len(payload)) || !strings.Contains(r.Header().Get("Link"), photo.Page) || r.Header().Get("Cache-Control") != "no-cache" || attempts.Load() != 6 {
			t.Fatalf("recovered download: HTTP %d, %d bytes, %v, upstream calls %d", r.Code, r.Body.Len(), r.Header(), attempts.Load())
		}
	}
}

type brokenPhotoStream struct{}

func (brokenPhotoStream) Read([]byte) (int, error) { return 0, io.ErrUnexpectedEOF }

func TestPhotoLoadSurvivesClientDisconnect(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	h, ok := index.Find("Невский 28")
	if !ok || h.Photo == nil {
		t.Fatal("missing bundled photo")
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	transport := photoTransport(func(r *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(entered)
		}
		select {
		case <-release:
		case <-r.Context().Done():
			return nil, r.Context().Err()
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(strings.NewReader("fixture image")), Request: r}, nil
	})
	old := http.DefaultTransport
	http.DefaultTransport = transport
	defer func() { http.DefaultTransport = old }()
	app := New(index, nil, nil, nil, "", nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	w := httptest.NewRecorder()
	done := make(chan struct{})
	go func() {
		app.ServeHTTP(w, httptest.NewRequestWithContext(ctx, "GET", h.Photo.URL, nil))
		close(done)
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("photo download did not start")
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("canceled request did not return")
	}
	close(release)
	checkAPIError(t, w, 502, "Could not load the photo")
	r := request(app, "GET", h.Photo.URL, "")
	if r.Code != 200 || r.Body.String() != "fixture image" || calls.Load() != 1 {
		t.Fatalf("reopened photo: %d %q, downloads %d", r.Code, r.Body, calls.Load())
	}
}

type unavailableDrawingStore struct{ fakeIllustrator }

func (*unavailableDrawingStore) Look(houses.House) (pictures.Picture, error) {
	return pictures.Picture{Status: pictures.Failed}, io.ErrUnexpectedEOF
}
func (*unavailableDrawingStore) Story(houses.House) (*pictures.Story, error) {
	return nil, io.ErrUnexpectedEOF
}
func (*unavailableDrawingStore) Orders(string) ([]pictures.Order, error) {
	return nil, io.ErrUnexpectedEOF
}
func (*unavailableDrawingStore) Reset() (int, error) { return 0, io.ErrUnexpectedEOF }

func TestDrawingStoreOutageOverHTTP(t *testing.T) {
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	h, ok := index.Find("Невский 28")
	if !ok {
		t.Fatal("missing bundled house")
	}
	s := localVisitors(t)
	user, owner := visitorSession(t, s, "guest"), visitorSession(t, s, "owner")
	store := &unavailableDrawingStore{}
	app := New(index, store, nil, nil, "fixture-code", s)
	path := illustrationPath + h.ID()
	for _, tc := range []struct {
		method, path, token, body string
		code                      int
		message                   string
	}{
		{"POST", path, user, "", 502, "Could not draw the picture"},
		{"GET", path + "/story", "", "", 500, "Could not read the story"},
		{"GET", "/v1/illustrations/mine", user, "", 500, "Could not read the drawings"},
		{"GET", "/v1/illustrations/problems", owner, "", 404, "Generation problems unavailable"},
		{"POST", "/v1/illustrations/reset", "", `{"code":"fixture-code"}`, 500, "Could not remove all drawings"},
		{"GET", path + "/beta/story", "", "", 404, "No such picture"},
	} {
		req := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.token != "" {
			req.Header.Set("Authorization", "Bearer "+tc.token)
		}
		r := httptest.NewRecorder()
		app.ServeHTTP(r, req)
		checkAPIError(t, r, tc.code, tc.message)
		if r.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s error was cacheable: %v", tc.path, r.Header())
		}
	}
	if store.started != 0 {
		t.Fatalf("attempted %d drawings despite failed lookup", store.started)
	}
}

func TestUnavailableMediaLinks(t *testing.T) {
	empty := New(nil, nil, nil, nil, "", nil)
	for _, id := range []string{"samui-old", "old-legacy"} {
		checkAPIError(t, request(empty, "GET", illustrationPath+id, ""), 404, "No such picture")
		checkAPIError(t, request(empty, "GET", houses.PhotoPath+id, ""), 404, "No such photo")
	}
	checkAPIError(t, request(empty, "GET", "/v1/illustrations/stats", ""), 404, "Houses are not drawn")
	index, err := loadHouses()
	if err != nil {
		t.Fatal(err)
	}
	app := New(index, nil, nil, nil, "", nil)
	checkAPIError(t, request(app, "GET", purposePath+"missing", ""), 404, "The purpose of the house is not known")
}

func TestSignInRequestLimitsAndCancellation(t *testing.T) {
	s := localVisitors(t)
	app := New(nil, nil, nil, nil, "", s)
	// A complete JSON value fits at exactly 4 KiB. One more byte reaches
	// the transport limit before the credentials can be validated.
	const jsonBody = `{"ticket":"unused","verifier":"unused"}`
	for _, extra := range []int{0, 1} {
		body := strings.Repeat(" ", 4096-len(jsonBody)+extra) + jsonBody
		r := request(app, "POST", "/v1/auth/session", body)
		if extra == 0 {
			checkAPIError(t, r, 403, "The ticket is not valid")
		} else {
			checkAPIError(t, r, 400, "Expected JSON with a ticket and a verifier")
		}
		if r.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(r.Header())
		}
	}
	start := request(app, "GET", "/v1/auth/start?provider=yandex&challenge=AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", "")
	page, err := url.Parse(start.Header().Get("Location"))
	if err != nil || start.Code != 302 || page.Query().Get("state") == "" {
		t.Fatalf("start: %v, %v", start.Header(), err)
	}
	r := request(app, "GET", CallbackPath+"?error=access_denied&state="+url.QueryEscape(page.Query().Get("state")), "")
	location, err := url.Parse(r.Header().Get("Location"))
	if err != nil || r.Code != 302 || location.Host != "app.example" || location.Query().Get("signin_error") != "denied" || location.Query().Has("signin") || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("canceled sign-in: %d %v %v", r.Code, r.Header(), err)
	}
}
