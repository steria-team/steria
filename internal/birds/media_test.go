package birds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

type fixtureMediaTrip func(*http.Request) (*http.Response, error)

func (r fixtureMediaTrip) RoundTrip(q *http.Request) (*http.Response, error) { return r(q) }
func fixtureMediaReply(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body))}
}
func fixtureMediaService(t *testing.T) *Service {
	t.Helper()
	env := map[string]string{"MAP_RESEARCH_DIR": t.TempDir(), "EBIRD_API_KEY": " fixture-secret-fixtureMedia "}
	s := Open(func(k string) string { return env[k] })
	if !s.Settings().Enabled || s.Settings().Audio {
		t.Fatalf("wrong state: %+v", s.Settings())
	}
	s.api.spacing = 0
	s.api.client.Transport = fixtureMediaTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("unmocked eBird") })
	s.media.client.Transport = fixtureMediaTrip(func(*http.Request) (*http.Response, error) { return nil, errors.New("unmocked media") })
	return s
}

const mediaTaxa = `{"results":[{"id":6001,"name":"Alcedo atthis","rank":"species","preferred_common_name":"Обыкновенный зимородок","ancestors":[{"rank":"family","preferred_common_name":"Зимородковые"}],"default_photo":{"id":44308634,"license_code":"cc-by","url":"https://inaturalist-open-data.s3.amazonaws.com/photos/44308634/square.jpg","attribution":"(c) Sevin Dee, some rights reserved (CC BY)"}}]}`
const mediaEmpty = `{"results":[]}`
const fixtureMediaXC = `{"recordings":[{"id":"2002","gen":"Alcedo","sp":"atthis","rec":"QA","lic":"https://creativecommons.org/licenses/by-nc-nd/4.0/","file":"https://xeno-canto.org/2002/download","type":"call","length":"0:41","q":"A"}]}`
const fixtureMediaSci = "Alcedo atthis"

type fixtureMediaStorage struct {
	ops   []string
	files map[string][]byte
}

func fixtureMediaWithBucket(t *testing.T, s *Service) *fixtureMediaStorage {
	t.Helper()
	store := &fixtureMediaStorage{files: map[string][]byte{}}
	s.media.token = "test-xc-sample"
	s.media.interval = 0
	s.media.bucket = newBirdBucket(s3.Options{
		BaseEndpoint: aws.String("https://fixture.invalid"), Region: "us-east-1", Credentials: credentials.NewStaticCredentialsProvider("mock-id", "fixture-s3-secret", ""),
		HTTPClient: &http.Client{Transport: fixtureMediaTrip(func(r *http.Request) (*http.Response, error) {
			if r.URL.Host != "fixture.invalid" {
				t.Fatalf("unexpected storage host %q", r.URL.Host)
			}
			store.ops = append(store.ops, r.Method+" "+r.URL.Path)
			if r.Method == "PUT" {
				b, e := io.ReadAll(r.Body)
				if e != nil {
					t.Fatal(e)
				}
				store.files[r.URL.Path] = b
			}
			if r.Method == "DELETE" {
				delete(store.files, r.URL.Path)
			}
			return fixtureMediaReply(200, ""), nil
		})},
	}, "test")
	return store
}
func fixtureMediaTransport(t *testing.T, s *Service, replies map[string]func(*http.Request) (*http.Response, error)) {
	t.Helper()
	s.media.interval = 0
	s.media.client.Transport = fixtureMediaTrip(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/api/3/recordings" && r.URL.Query().Get("per_page") != "50" {
			t.Fatal("xeno-canto v3 requires 50 to 500 records per page")
		}
		if r.URL.Path != "/api/3/recordings" && r.URL.Query().Has("key") {
			t.Fatal("XC token propagated")
		}
		if f, ok := replies[r.URL.Path]; ok {
			return f(r)
		}
		t.Errorf("unhandled source call %s", r.URL.Path)
		return nil, errors.New("fixture missing")
	})
}
func fixtureMediaAnswer(code int, text string) func(*http.Request) (*http.Response, error) {
	return func(r *http.Request) (*http.Response, error) { return fixtureMediaReply(code, text), nil }
}
func TestBirdStorageMediaLicenses(t *testing.T) {
	for _, tc := range []struct {
		license string
		want    bool
	}{{"cc0", true}, {"cc-by", true}, {"cc-by-nc", true}, {"", false}, {"©", false}, {"cc-by-nc-nd", false}, {"cc-by-sa", false}, {"all-rights-reserved", false}} {
		p := naturePhoto{ID: 44308634, URL: "https://inaturalist-open-data.s3.amazonaws.com/photos/44308634/square.jpg", Attribution: "(c) Sevin Dee, some rights reserved (CC BY)", License: tc.license}
		v, ok := inatPhoto(p)
		if ok != tc.want {
			t.Errorf("%q admitted=%v", tc.license, ok)
		}
		if ok && (v.Author != "Sevin Dee" || strings.Contains(v.URL, "square.") || !strings.Contains(v.ThumbnailURL, "small.") || v.LicenseURL == "") {
			t.Errorf("bad projection %+v", v)
		}
		p.Attribution = ""
		if _, ok := inatPhoto(p); ok {
			t.Error("anonymous content retained")
		}
	}
	var payload struct{ Recordings []voice }
	if err := json.Unmarshal([]byte(fixtureMediaXC), &payload); err != nil {
		t.Fatal(err)
	}
	v := payload.Recordings[0]
	if media, ok := parseVoice(fixtureMediaSci, v); !ok || media.Duration != 41 || media.Author != "QA" {
		t.Error("missing legitimate recording")
	}
	if _, ok := parseVoice("Egretta garzetta", v); ok {
		t.Error("different species")
	}
	for _, lic := range []string{"", "©", "https://creativecommons.org.invalid/licenses/by-nc/4.0/"} {
		v.Lic = lic
		if _, ok := parseVoice(fixtureMediaSci, v); ok {
			t.Error("unlicensed recording included")
		}
	}
}
func TestBirdStorageMediaLookupNoBucketAnd429(t *testing.T) {
	s := fixtureMediaService(t)
	n := 0
	fixtureMediaTransport(t, s, map[string]func(*http.Request) (*http.Response, error){
		"/v1/taxa": func(r *http.Request) (*http.Response, error) {
			n++
			if n == 1 {
				return fixtureMediaReply(429, "quota"), nil
			}
			return fixtureMediaReply(200, mediaTaxa), nil
		},
		"/v1/observations": fixtureMediaAnswer(200, mediaEmpty),
	})
	got, err := s.media.Lookup(context.Background(), fixtureMediaSci)
	if err != nil || n != 2 || len(got.Photos) != 1 || len(got.Recordings) != 0 || got.Russian != "Обыкновенный зимородок" || got.Family != "Зимородковые" {
		t.Fatal(n, got, err)
	}
	if !strings.HasSuffix(got.Photos[0].URL, "/medium.jpg") {
		t.Fatal("missing direct iNaturalist photo")
	}
}
func TestBirdStorageXCFailClosed(t *testing.T) {
	for _, code := range []int{401, 403, 429, 503} {
		t.Run(fmt.Sprint(code), func(t *testing.T) {
			s := fixtureMediaService(t)
			fixtureMediaWithBucket(t, s)
			requests := 0
			var logs bytes.Buffer
			before := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(before)
			fixtureMediaTransport(t, s, map[string]func(*http.Request) (*http.Response, error){
				"/api/3/recordings": func(r *http.Request) (*http.Response, error) {
					requests++
					return fixtureMediaReply(code, "test-xc-sample"), nil
				},
			})
			var result MediaResult
			err := s.media.voices(context.Background(), fixtureMediaSci, &result)
			if err == nil || len(result.Recordings) != 0 {
				t.Fatal("expected unavailable")
			}
			if code == 401 || code == 403 {
				_ = s.media.voices(context.Background(), fixtureMediaSci, &result)
				if requests != 1 || time.Until(s.media.blocked["xeno-canto"]) < 59*time.Minute {
					t.Fatal("bad credential cooldown")
				}
			} else if requests != 3 {
				t.Fatal("retry budget", requests)
			}
			if strings.Contains(fmt.Sprint(err, logs.String()), "test-xc-sample") {
				t.Fatal("secret in errors or logs")
			}
		})
	}
}
func TestBirdStorageMediaBucket(t *testing.T) {
	s := fixtureMediaService(t)
	storage := fixtureMediaWithBucket(t, s)
	var jpegData bytes.Buffer
	if err := jpeg.Encode(&jpegData, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil); err != nil {
		t.Fatal(err)
	}
	photo := jpegData.Bytes()
	audio := []byte("ID3\x04\x00\x00\x00\x00\x00\x01\x00")
	fixtureMediaTransport(t, s, map[string]func(*http.Request) (*http.Response, error){
		"/v1/taxa": fixtureMediaAnswer(200, mediaTaxa), "/v1/observations": fixtureMediaAnswer(200, mediaEmpty),
		"/photos/44308634/medium.jpg": fixtureMediaAnswer(200, string(photo)),
		"/photos/44308634/small.jpg":  fixtureMediaAnswer(200, string(photo)),
		"/api/3/recordings":           fixtureMediaAnswer(200, fixtureMediaXC),
		"/2002/download": func(r *http.Request) (*http.Response, error) {
			v := fixtureMediaReply(200, string(audio))
			v.Header.Set("Content-Type", "audio/mpeg")
			return v, nil
		},
	})
	got, err := s.media.Lookup(context.Background(), fixtureMediaSci)
	if err != nil || len(got.Photos) != 1 || len(got.Recordings) != 1 || len(storage.files) != 3 {
		t.Fatal(err, storage.ops)
	}
	if !bytes.Equal(storage.files["/test/"+got.Recordings[0].Key], audio) {
		t.Fatal("changed bytes")
	}
	data := s.media.Public(mediaFiles(got))
	if len(data) != 2 {
		t.Fatal("lost media")
	}
	for _, item := range data {
		u, e := url.Parse(item.URL)
		if e != nil || u.Host != "fixture.invalid" || u.Query().Get("X-Amz-Expires") != "86400" || item.Key != "" || item.ThumbnailKey != "" || strings.Contains(item.URL, "fixture-s3-secret") {
			t.Error("bad public signing")
		}
	}
	ops := len(storage.ops)
	// Monthly sync must still check both providers, but may not download
	// or PUT identical objects again. An old attribution is not reused.
	fixtureMediaTransport(t, s, map[string]func(*http.Request) (*http.Response, error){
		"/v1/taxa":          fixtureMediaAnswer(200, strings.Replace(mediaTaxa, "Sevin Dee", "Changed Author", 1)),
		"/v1/observations":  fixtureMediaAnswer(200, mediaEmpty),
		"/api/3/recordings": fixtureMediaAnswer(200, fixtureMediaXC),
	})
	fresh, err := s.media.refresh(t.Context(), fixtureMediaSci, mediaFiles(got))
	if err != nil || len(storage.ops) != ops || len(fresh.Photos) != 1 || fresh.Photos[0].Author != "Changed Author" || len(fresh.Recordings) != 1 || fresh.Recordings[0].Key != got.Recordings[0].Key {
		t.Fatal("unchanged object downloaded again or old credits retained", err)
	}
	if err := s.media.Remove(context.Background(), mediaFiles(got), got.Photos); err != nil || len(storage.files) != 2 {
		t.Error("delete failed", err)
	}
}
func TestBirdStorageProviderIsolation(t *testing.T) {
	for _, provider := range []string{"inaturalist", "xeno-canto", "commons"} {
		t.Run(provider, func(t *testing.T) {
			s := fixtureMediaService(t)
			fixtureMediaWithBucket(t, s)
			tc := taxon{Code: "comkin1", Scientific: fixtureMediaSci}
			old := asset{Scientific: fixtureMediaSci, Checked: time.Now().Add(-35 * day), Data: MediaResult{
				Photos:     []Media{{Author: "A", Key: "birds/v1/old-image", License: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Source: "iNaturalist", SourceURL: "https://www.inaturalist.org/photos/123"}},
				Recordings: []Media{{Author: "A", Key: "birds/v1/old-audio", License: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Source: "xeno-canto", SourceURL: "https://xeno-canto.org/456"}},
			}}
			s.assets[tc.Code] = old
			// iNaturalist and Commons explicitly returned an empty source result;
			// xeno-canto did likewise. Only the failing provider may keep its cache.
			resp := map[string]func(*http.Request) (*http.Response, error){
				"/v1/taxa":          fixtureMediaAnswer(200, mediaEmpty),
				"/w/api.php":        fixtureMediaAnswer(200, `{"query":{"pages":{}}}`),
				"/api/3/recordings": fixtureMediaAnswer(200, `{"recordings":[]}`),
			}
			key := map[string]string{"inaturalist": "/v1/taxa", "commons": "/w/api.php", "xeno-canto": "/api/3/recordings"}[provider]
			resp[key] = fixtureMediaAnswer(503, "source error")
			fixtureMediaTransport(t, s, resp)
			s.syncAsset(context.Background(), tc)
			refreshed := s.assets[tc.Code]
			if refreshed.Retry.IsZero() {
				t.Error("no retry")
			}
			if provider == "xeno-canto" && len(refreshed.Data.Recordings) == 0 {
				t.Error("lost cached recording")
			}
			if provider == "inaturalist" && len(refreshed.Data.Photos) == 0 {
				t.Error("lost cached photo")
			}
			if provider == "xeno-canto" && len(refreshed.Data.Photos) > 0 {
				t.Error("iNaturalist removed photo still published because unrelated XC failed")
			}
			if provider != "xeno-canto" && len(refreshed.Data.Recordings) > 0 {
				t.Error("XC removed recording still published because unrelated photo source failed")
			}
		})
	}
}

func TestBirdStoragePartialEnvelope(t *testing.T) {
	for _, scope := range []string{"inaturalist", "xeno-canto"} {
		t.Run(scope, func(t *testing.T) {
			s := fixtureMediaService(t)
			fixtureMediaWithBucket(t, s)
			replies := map[string]func(*http.Request) (*http.Response, error){
				"/v1/taxa":          fixtureMediaAnswer(200, `{"error":"unexpected shape"}`),
				"/api/3/recordings": fixtureMediaAnswer(200, `{"error":"unexpected shape"}`),
			}
			fixtureMediaTransport(t, s, replies)
			var m MediaResult
			var err error
			if scope == "inaturalist" {
				err = s.media.photos(context.Background(), fixtureMediaSci, &m)
			} else {
				err = s.media.voices(context.Background(), fixtureMediaSci, &m)
			}
			if err == nil {
				t.Fatal("HTTP 200 without a result collection must not authorize purge of the last good media")
			}
		})
	}
}

func TestBirdStorageProviderAttributionUnavailable(t *testing.T) {
	s := fixtureMediaService(t)
	fixtureMediaWithBucket(t, s)
	bad := Media{URL: "https://static.inaturalist.org/photos/1/medium.jpg", Source: "iNaturalist", Author: "A", License: "©", SourceURL: "https://www.inaturalist.org/photos/1", LicenseURL: "https://www.inaturalist.org/pages/terms", Type: "photo"}
	if len(s.media.Public([]Media{bad})) != 0 {
		t.Fatal("existing cached © content would be projected even though new import rejects it")
	}
}
