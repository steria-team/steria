package httpapi

import (
	"compress/gzip"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestMapFeaturesAreCompressedOnRequest(t *testing.T) {
	m, err := citymap.Load(t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer m.Close()
	app := New(nil, nil, nil, nil, "", nil, m)
	get := func(encoding string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", "/v1/map/features?city=spb&bbox=30.33,59.93,30.34,59.94&zoom=15", nil)
		r.Header.Set("Accept-Encoding", encoding)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != http.StatusOK || !strings.Contains(strings.Join(w.Header().Values("Vary"), ","), "Accept-Encoding") {
			t.Fatal(encoding, w.Code, w.Header())
		}
		return w
	}
	plain := get("identity")
	if plain.Header().Get("Content-Encoding") != "" || !strings.HasPrefix(plain.Body.String(), "{") {
		t.Fatal(plain.Header(), plain.Body)
	}
	if refused := get("br, gzip;q=0"); refused.Header().Get("Content-Encoding") != "" {
		t.Fatal(refused.Header())
	}
	for range 2 { // the second answer reuses the compressor
		packed := get("gzip, deflate, br")
		if packed.Header().Get("Content-Encoding") != "gzip" {
			t.Fatal(packed.Header())
		}
		reader, err := gzip.NewReader(packed.Body)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(reader)
		if err != nil || string(body) != plain.Body.String() {
			t.Fatalf("%v: %s", err, body)
		}
	}
}
