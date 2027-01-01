package httpapi

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPhotoProxyFirst(t *testing.T) {
	loads, refusal := 0, 404
	proxy := newPhotoProxy(nil)
	proxy.client = &http.Client{Transport: photoTransport(func(r *http.Request) (*http.Response, error) {
		loads++
		if strings.Contains(r.URL.Path, "/thumb/") {
			return &http.Response{StatusCode: refusal, Body: io.NopCloser(strings.NewReader("")), Header: http.Header{}}, nil
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("picture")), Header: http.Header{"Content-Type": {"image/jpeg"}}}, nil
	})}
	const root = "https://upload.wikimedia.org/wikipedia/commons/"
	sources := []string{root + "thumb/a/ab/A.jpg/960px-A.jpg", root + "a/ab/A.jpg"}
	for range 2 {
		file, source, err := proxy.first(t.Context(), "id", sources)
		if err != nil || source != sources[1] || string(file.body) != "picture" {
			t.Fatal(file, source, err)
		}
	}
	if loads != 3 {
		t.Fatalf("the picture was loaded again: %d loads", loads)
	}
	if _, _, err := proxy.first(t.Context(), "other", sources[:1]); err == nil {
		t.Fatal("a missing picture was accepted")
	}
	loads, refusal = 0, 429
	if _, _, err := proxy.first(t.Context(), "busy", sources); err == nil || loads != 1 {
		t.Fatalf("a busy Wikimedia was asked %d times: %v", loads, err)
	}
}
