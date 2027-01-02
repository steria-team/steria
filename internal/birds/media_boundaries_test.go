package birds

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestBucketConfigurationAndFailedOperations(t *testing.T) {
	values := map[string]string{"BIRDS_BUCKET_NAME": "fixture", "BIRDS_BUCKET_ENDPOINT": "https://storage.invalid", "BIRDS_BUCKET_REGION": "us-east-1", "BIRDS_BUCKET_ACCESS_KEY_ID": "sample", "BIRDS_BUCKET_SECRET_ACCESS_KEY": "fixture-secret"}
	env := func(k string) string { return values[k] }
	b := openBirdBucket(env)
	if b == nil || b.sign("birds/v1/sample") == "" {
		t.Fatal("bucket setup")
	}
	for k, v := range values {
		values[k] = " "
		if openBirdBucket(env) != nil {
			t.Fatal("accepted incomplete bucket", k)
		}
		values[k] = v
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if b.put(ctx, "birds/v1/sample", "image/jpeg", nil) == nil || b.remove(ctx, "birds/v1/sample") == nil || b.remove(t.Context(), "elsewhere") == nil {
		t.Fatal("accepted invalid request")
	}
	if (&MediaService{bucket: b}).Remove(ctx, []Media{{Key: "birds/v1/sample"}}, nil) == nil {
		t.Fatal("lost deletion error")
	}
	if (&MediaService{}).Remove(ctx, nil, nil) != nil {
		t.Fatal("unconfigured storage")
	}
}
func TestMediaBudgetRejectionAndCancellation(t *testing.T) {
	s, _ := testGuide(t)
	m := s.media
	m.costs = []mediaCost{{at: time.Now().Add(-25 * time.Hour), bytes: 25_000_000_000}, {at: time.Now().Add(-2 * time.Hour), bytes: 19_000_000_000}}
	if !m.budget(5_000_000_000) || m.budget(1) || len(m.costs) != 2 {
		t.Fatal("wrong rolling window")
	}
	m.costs = []mediaCost{{at: time.Now().Add(-2 * time.Hour), bytes: 24_000_000_000}}
	if m.budget(1) {
		t.Fatal("exceeded daily budget")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if awaitMedia(ctx, time.Hour) == nil || awaitMedia(t.Context(), time.Millisecond) != nil {
		t.Fatal("wait")
	}
	if _, err := m.Lookup(t.Context(), "bad"); err == nil {
		t.Fatal("invalid taxon")
	}
	if _, err := m.save(t.Context(), "name", Media{}, true, nil); err == nil {
		t.Fatal("cannot download audio without storage")
	}
	for _, address := range []string{"http://static.inaturalist.org/a", "https://untrusted.test/image", "https://user@static.inaturalist.org/test"} {
		if _, _, err := m.fetch(t.Context(), "inaturalist", address, true); err == nil {
			t.Fatal(address)
		}
	}
	trusted := httptestRequest("https://static.inaturalist.org/media")
	if m.client.CheckRedirect(trusted, []*http.Request{trusted}) != nil || m.client.CheckRedirect(trusted, []*http.Request{httptestRequest("https://xeno-canto.org/api/3/recordings?key=fixture")}) == nil {
		t.Fatal("redirect policy")
	}
	for _, kind := range []string{"transport", "oversize", "empty", "invalid", "retry-after"} {
		ctx, cancel := context.WithCancel(t.Context())
		m.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			response := fixtureMediaReply(200, "bad")
			switch kind {
			case "transport":
				return nil, errors.New("private provider detail")
			case "oversize":
				response.ContentLength = 16 << 20
			case "empty":
				response = fixtureMediaReply(200, "")
				response.ContentLength = -1
			case "retry-after":
				response.StatusCode = 429
				response.Header.Set("Retry-After", "60")
				cancel()
			}
			return response, nil
		})
		if err := m.read(ctx, "inaturalist", inatV1+"taxa", nil, &map[string]any{}); err == nil || strings.Contains(err.Error(), "private provider detail") {
			t.Fatal(kind, err)
		}
		cancel()
	}
}
func httptestRequest(raw string) *http.Request { u, _ := url.Parse(raw); return &http.Request{URL: u} }
func TestCandidateSelectionAndLimits(t *testing.T) {
	s, _ := testGuide(t)
	m := s.media
	photos := []map[string]any{{"id": 123, "url": "https://bad.invalid/square.jpg"}, {"id": 321, "hidden": true}}
	for _, id := range []int{44308634, 1, 2, 3, 4, 5, 6} {
		photos = append(photos, map[string]any{"id": id, "url": fmt.Sprintf("https://static.inaturalist.org/photos/%d/square.jpg", id), "attribution_name": "Fixture", "license_code": "cc0"})
	}
	raw, _ := json.Marshal(photos)
	data := `{"results":[{"taxon":{"id":6001},"photos":` + string(raw) + `}]}`
	m.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/taxa" {
			return fixtureMediaReply(200, strings.Replace(mediaTaxa, `[{"id":6001`, `[{"id":0},{"id":6001`, 1)), nil
		}
		return fixtureMediaReply(200, data), nil
	})
	got, err := m.Lookup(t.Context(), fixtureMediaSci)
	if err != nil || len(got.Photos) != 5 || len(m.Public(got.Photos)) != 5 {
		t.Fatal("invalid attribution or limit", err, len(got.Photos))
	}
	data = "{}"
	if err := m.photos(t.Context(), fixtureMediaSci, &MediaResult{}); err == nil {
		t.Fatal("missing observations array")
	}
	fixtureMediaWithBucket(t, s)
	m.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Path == "/v1/taxa" {
			return fixtureMediaReply(200, mediaTaxa), nil
		}
		if r.URL.Path == "/v1/observations" {
			return fixtureMediaReply(200, mediaEmpty), nil
		}
		if strings.HasSuffix(r.URL.Path, "medium.jpg") {
			return fixtureMediaReply(200, "\xff\xd8\xffJPEG"), nil
		}
		return fixtureMediaReply(404, ""), nil
	})
	if err := m.photos(t.Context(), fixtureMediaSci, &MediaResult{}); err == nil {
		t.Fatal("missing thumbnail")
	}
}
func TestAudioRankingLimitsAndInvalidBytes(t *testing.T) {
	s, _ := testGuide(t)
	fixtureMediaWithBucket(t, s)
	var voices []voice
	for _, id := range []string{"1", "1", "2", "3", "4", "5", "6", "7", "8", "9"} {
		v := voice{ID: id, Gen: "Alcedo", Sp: "atthis", Rec: "Example", Lic: "https://creativecommons.org/licenses/by-nc-nd/4.0/", File: "//xeno-canto.org/" + id + "/download", Type: "call", Length: "0:11", Q: "A"}
		switch id {
		case "1":
			v.Type = "song"
			v.Length = "unknown"
		case "2":
			v.File = "https://invalid.test/file"
		case "9":
			v.Type = "other"
		}
		voices = append(voices, v)
	}
	raw, _ := json.Marshal(map[string]any{"recordings": voices})
	s.media.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		switch r.URL.Path {
		case "/api/3/recordings":
			return fixtureMediaReply(200, string(raw)), nil
		case "/3/download":
			return fixtureMediaReply(200, "not audio"), nil
		case "/4/download":
			x := fixtureMediaReply(200, "html")
			x.Header.Set("Content-Type", "audio/mpeg")
			return x, nil
		default:
			return fixtureMediaReply(200, "ID3\x04\x00\x00\x00\x00\x00\x01\x00"), nil
		}
	})
	var result MediaResult
	err := s.media.voices(t.Context(), fixtureMediaSci, &result)
	if err == nil || len(result.Recordings) != 5 || result.Recordings[0].Type != "song" || result.Recordings[0].Duration != 0 || songRank("unknown") != 2 {
		t.Fatal("voice priority or file validation", err, len(result.Recordings))
	}
}
func TestCommonsVerifiedFallback(t *testing.T) {
	s, _ := testGuide(t)
	fixtureMediaWithBucket(t, s)
	row := `{"url":"https://upload.wikimedia.org/bird.jpg","thumburl":"https://upload.wikimedia.org/small.jpg","descriptionurl":"https://commons.wikimedia.org/wiki/File:Bird.jpg","extmetadata":{"Artist":{"value":"<a>Example</a>"},"LicenseUrl":{"value":"https://creativecommons.org/licenses/by-sa/4.0/"}}}`
	source := `{"query":{"pages":{"1":{"imageinfo":[{},` + strings.Replace(row, "bird.jpg", "bird.svg", 1) + "," + row + `]}}}}`
	for _, mode := range []string{"bad-envelope", "bad-media", "success"} {
		s.media.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if r.URL.Path == "/w/api.php" {
				if mode == "bad-envelope" {
					return fixtureMediaReply(200, "{}"), nil
				}
				return fixtureMediaReply(200, source), nil
			}
			if mode == "bad-media" {
				return fixtureMediaReply(200, "not an image"), nil
			}
			return fixtureMediaReply(200, "\xff\xd8\xffJPEG"), nil
		})
		var got MediaResult
		err := s.media.commons(t.Context(), fixtureMediaSci, &got)
		if mode != "success" {
			if err == nil {
				t.Fatal(mode)
			}
			continue
		}
		if err != nil || len(got.Photos) != 1 || got.Photos[0].Author != "Example" || got.Photos[0].License != "CC BY-SA 4.0" {
			t.Fatal("missing Commons attribution", err)
		}
	}
}

// The public v3 example includes original WAVs larger than 16 MiB as
// well as MP3s. The transport below does not use a key or real audio.
func TestXCOriginalFormatAndRedirects(t *testing.T) {
	s, _ := testGuide(t)
	store := fixtureMediaWithBucket(t, s)
	const metadata = `{"recordings":[
 {"id":"1154497","gen":"Larus","sp":"fuscus","rec":"Fixture author","file-name":"XC1154497-original.wav","type":"alarm call","q":"A","file":"https://xeno-canto.org/1154497/download","length":"1:33","lic":"https://creativecommons.org/licenses/by-nc-sa/4.0/"},
 {"id":"1065457","gen":"Larus","sp":"fuscus","rec":"Fixture author","file-name":"XC1065457-original.mp3","type":"flight call","q":"A","file":"https://xeno-canto.org/1065457/download","length":"0:10","lic":"https://creativecommons.org/licenses/by-nc-sa/4.0/","sono":{"small":"https://xeno-canto.org/sounds/spectrograms/ABC/1065457/grey-small.png"}}
 ]}`
	var n int
	redirect := func(to string) *http.Response {
		v := fixtureMediaReply(302, "")
		v.Header.Set("Location", to)
		return v
	}
	s.media.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
		n++
		if r.URL.Path == "/api/3/recordings" {
			return fixtureMediaReply(200, metadata), nil
		}
		if r.URL.Query().Has("key") || strings.Contains(r.Referer(), s.media.token) {
			t.Fatal("XC token leaked")
		}
		switch r.URL.Path {
		case "/1065457/download":
			if n != 2 {
				t.Fatal("compact original did not take priority")
			}
			return redirect("https://static.xeno-canto.org/sounds/ABC/XC1065457-original.mp3"), nil
		case "/sounds/ABC/XC1065457-original.mp3":
			return fixtureMediaReply(200, "ID3\x04\x00\x00\x00\x00\x00\x01\x00"), nil
		case "/1154497/download":
			x := fixtureMediaReply(200, "")
			x.ContentLength = 26854704
			return x, nil
		}
		t.Fatalf("unexpected download host %s", r.URL.Host)
		return nil, errMedia
	})
	var got MediaResult
	if err := s.media.voices(t.Context(), "Larus fuscus", &got); err != nil || len(got.Recordings) != 1 || len(store.files) != 1 || got.Recordings[0].Duration != 10 || got.Recordings[0].Sonogram == "" {
		t.Fatal("XC v3 selection", err)
	}
	if public := s.media.Public(got.Recordings); len(public) != 1 || public[0].Sonogram != "" {
		t.Fatal("unproxied metadata in response")
	}
	for _, to := range []string{"https://outside.invalid/private", "https://static.xeno-canto.org/file?key=sensitive", "https://u:p@xeno-canto.org/file"} {
		calls := 0
		s.media.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { calls++; return redirect(to), nil })
		if _, _, err := s.media.fetch(t.Context(), "xeno-canto", "https://xeno-canto.org/1065457/download", true); err == nil || calls != 1 {
			t.Fatal("unsafe redirect followed")
		}
	}
}

func TestBirdMediaRequestMetrics(t *testing.T) {
	s, _ := testGuide(t)
	fixtureMediaWithBucket(t, s)
	var observed []string
	s.media.report = func(source, kind string, code int, d time.Duration, hit bool, n int) {
		observed = append(observed, fmt.Sprintf("%s %s %d %t %d", source, kind, code, hit, n))
	}
	fixtureMediaTransport(t, s, map[string]func(*http.Request) (*http.Response, error){
		"/v1/taxa":          fixtureMediaAnswer(200, mediaTaxa),
		"/v1/observations":  fixtureMediaAnswer(200, mediaEmpty),
		"/api/3/recordings": fixtureMediaAnswer(403, "denied"),
	})
	old := []Media{{Key: mediaObjectKey(fixtureMediaSci, "https://inaturalist-open-data.s3.amazonaws.com/photos/44308634/medium.jpg"), ThumbnailKey: mediaObjectKey(fixtureMediaSci, "https://inaturalist-open-data.s3.amazonaws.com/photos/44308634/small.jpg")}}
	_, _ = s.media.refresh(t.Context(), fixtureMediaSci, old)
	want := "inaturalist taxa 200 false 1,inaturalist observations 200 false 0,inaturalist file 200 true 1,inaturalist file 200 true 1,xeno-canto recordings 403 false 0"
	if strings.Join(observed, ",") != want {
		t.Fatal(observed)
	}
}

func TestWorkerAndSignerCancellation(t *testing.T) {
	s, _ := testGuide(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.assetsLoop(ctx, nil)
	fixtureMediaWithBucket(t, s)
	options := s.media.bucket.client.Options()
	options.Credentials = nil
	if bad := newBirdBucket(options, "test"); bad.sign("birds/v1/abc") != "" {
		t.Fatal("signed without credentials")
	}
}
