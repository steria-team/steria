package httpapi

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

func TestOwnerLocalPhotoExactAuthorizationAndDisabled(t *testing.T) {
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	v, e := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	owner, visitor := visitorSession(t, v, "owner"), visitorSession(t, v, "visitor")
	app := New(nil, nil, nil, nil, "", v, m)
	base := ownerLocalPhotoRoute + "/msk-osm-way-1"
	sid := strings.Repeat("a", 32)
	for _, p := range []struct{ method, path, intent string }{{"GET", base, ""}, {"HEAD", base, ""}, {"POST", base + "/stage", "explicit-photo-upload"}, {"GET", base + "/preview/" + sid, ""}, {"HEAD", base + "/preview/" + sid, ""}, {"POST", base + "/publish", "explicit-photo-publish"}, {"POST", base + "/discard", "explicit-photo-discard"}} {
		for _, header := range []string{"", "Bearer " + visitor, owner, "Basic " + owner, "Bearer  " + owner, "Bearer"} {
			r := httptest.NewRequest(p.method, p.path, strings.NewReader("untrusted"))
			if header != "" {
				r.Header.Set("Authorization", header)
			}
			r.Header.Set("X-Steria-Intent", p.intent)
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			if w.Code != 403 || w.Header().Get("Cache-Control") != "no-store" {
				t.Fatal(p, w.Code, w.Body.String())
			}
		}
		r := httptest.NewRequest(p.method, p.path, nil)
		r.Header.Add("Authorization", "Bearer "+owner)
		r.Header.Add("Authorization", "Bearer "+visitor)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal("duplicate auth", p, w.Code)
		}
	}
	for _, tc := range []struct {
		method, path, intent, body string
		code                       int
	}{
		{"GET", base, "", "", 503}, {"GET", base + "/preview/" + sid, "", "", 503},
		{"POST", base + "/stage", "", "", 428}, {"POST", base + "/stage", "explicit-photo-upload", "", 503},
		{"POST", base + "/publish", "", "{}", 428}, {"POST", base + "/publish", "explicit-photo-publish", `{"url":"https://invalid.example"}`, 400},
		{"POST", base + "/publish", "explicit-photo-publish", "{}", 503}, {"POST", base + "/discard", "explicit-photo-discard", "{}", 503},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+owner)
		r.Header.Set("X-Steria-Intent", tc.intent)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.code || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(tc, w.Code, w.Body.String())
		}
	}
	for _, p := range []string{"/v1/photo/msk-unknown", "/v1/photo/msk-unknown/provenance"} {
		r := httptest.NewRequest("GET", p, nil)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatal(p, w.Code)
		}
	}
}

func fixtureLocalJPEG(t *testing.T) []byte {
	t.Helper()
	var b bytes.Buffer
	if e := jpeg.Encode(&b, image.NewRGBA(image.Rect(0, 0, 64, 64)), nil); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func localMultipart(t *testing.T, metadata, declared string, body []byte, duplicate bool) *http.Request {
	t.Helper()
	var b bytes.Buffer
	mw := multipart.NewWriter(&b)
	if e := mw.WriteField("metadata", metadata); e != nil {
		t.Fatal(e)
	}
	h := make(textproto.MIMEHeader)
	h.Set("Content-Disposition", `form-data; name="photo"; filename="../../discarded.jpg"`)
	h.Set("Content-Type", declared)
	p, e := mw.CreatePart(h)
	if e != nil {
		t.Fatal(e)
	}
	if _, e = p.Write(body); e != nil {
		t.Fatal(e)
	}
	if duplicate {
		if e = mw.WriteField("metadata", metadata); e != nil {
			t.Fatal(e)
		}
	}
	if e = mw.Close(); e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("POST", "/", bytes.NewReader(b.Bytes()))
	r.Header.Set("Content-Type", mw.FormDataContentType())
	return r
}
func TestOwnerLocalPhotoMultipartLimits(t *testing.T) {
	raw := fixtureLocalJPEG(t)
	metadata := `{"author":"Fixture","rights_basis":"owner_created","rights_attested":true}`
	for _, tc := range []struct {
		metadata, mime string
		body           []byte
		duplicate      bool
		want           error
	}{
		{metadata, "image/jpeg", raw, false, nil},
		{metadata, "image/png", raw, false, citymap.ErrOwnerLocalInvalid},
		{metadata, "text/html", []byte("<svg>"), false, citymap.ErrOwnerLocalInvalid},
		{`{"url":"https://invalid.example"}`, "image/jpeg", raw, false, citymap.ErrOwnerLocalInvalid},
		{metadata, "image/jpeg", raw, true, citymap.ErrOwnerLocalInvalid},
		{metadata, "image/jpeg", make([]byte, citymap.OwnerLocalPhotoInputLimit+1), false, citymap.ErrOwnerLocalTooLarge},
	} {
		in, body, e := parseOwnerLocalMultipart(httptest.NewRecorder(), localMultipart(t, tc.metadata, tc.mime, tc.body, tc.duplicate))
		if !errors.Is(e, tc.want) {
			t.Fatal(tc.mime, e, tc.want)
		}
		if e == nil && (!bytes.Equal(body, raw) || in.Author != "Fixture") {
			t.Fatal(in, len(body))
		}
	}
}

type noLocalUploadNetwork struct{ t *testing.T }

func (f noLocalUploadNetwork) RoundTrip(*http.Request) (*http.Response, error) {
	f.t.Fatal("local photo touched network")
	return nil, io.EOF
}

func TestOwnerLocalProxyNeverUsesExternalSource(t *testing.T) {
	raw := fixtureLocalJPEG(t)
	sum := sha256.Sum256(raw)
	off := false
	p := &houses.Photo{ID: "msk-fixture", LocalContentID: strings.Repeat("a", 32), SourceSHA256: hex.EncodeToString(sum[:]), Usage: houses.PhotoDisplayOnly, GenerationEligible: &off}
	proxy := newPhotoProxy(func(string) (*houses.Photo, bool) { return p, true })
	proxy.client.Transport = noLocalUploadNetwork{t}
	proxy.local = func(id, content string) ([]byte, error) {
		if id != p.ID || content != p.LocalContentID {
			t.Fatal(id, content)
		}
		return raw, nil
	}
	f, _, e := proxy.request(context.Background(), p)
	if e != nil || !bytes.Equal(f.body, raw) {
		t.Fatal(e)
	}
	p.Source = "https://untrusted.invalid"
	if _, _, e = proxy.request(context.Background(), p); e == nil {
		t.Fatal("local source URL allowed")
	}
	p.Source = ""
	proxy.local = func(string, string) ([]byte, error) { return []byte("malicious"), nil }
	if _, _, e = proxy.request(context.Background(), p); e == nil {
		t.Fatal("tampered local image allowed")
	}
}
