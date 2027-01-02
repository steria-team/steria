package birds

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func tripResponse(code int, body string) *http.Response {
	return &http.Response{StatusCode: code, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(body))}
}
func testGuide(t *testing.T) (*Service, func(string) string) {
	t.Helper()
	env := map[string]string{"MAP_RESEARCH_DIR": t.TempDir(), "EBIRD_API_KEY": " test-token "}
	getenv := func(k string) string { return env[k] }
	s := Open(getenv)
	s.api.spacing = 0
	s.media.interval = 0
	s.api.client.Transport = roundTripFunc(func(req *http.Request) (*http.Response, error) {
		t.Errorf("unexpected request: %s", req.URL.Path)
		return nil, errSource
	})
	s.media.client.Transport = s.api.client.Transport
	return s, getenv
}
func callBirds(t *testing.T, s *Service, path string, status int, body ...string) string {
	t.Helper()
	method := "GET"
	if len(body) > 0 {
		method = "POST"
	}
	req := httptest.NewRequest(method, "/v1/birds/"+path, strings.NewReader(strings.Join(body, "")))
	code, out := s.Handle(req)
	data, err := json.Marshal(out)
	if code != status || err != nil || strings.Contains(string(data), "test-token") {
		t.Fatalf("%s: %d %v %s", path, code, err, data)
	}
	return string(data)
}
func TestSettingsPersistenceAndFailures(t *testing.T) {
	no := Open(func(string) string { return "" })
	no.Run(t.Context())
	callBirds(t, no, "settings", 200)
	callBirds(t, no, "settings", 404, `{"enabled":true}`)
	callBirds(t, no, "species", 404)
	for _, v := range []map[string]string{{"EBIRD_API_KEY": "k"}, {"EBIRD_API_KEY": "k", "MAP_BIRDS_ENABLED": "false"}, {"EBIRD_API_KEY": "   ", "PICTURES_DIR": t.TempDir()}} {
		if Open(func(k string) string { return v[k] }).Settings().Available {
			t.Fatal("enabled with incomplete environment")
		}
	}
	s, env := testGuide(t)
	if !s.Settings().Available || s.Settings().Audio || !s.Settings().Enabled {
		t.Fatal(s.Settings())
	}
	for _, bad := range []string{"", "{}", `{"enabled":1}`, `{"enabled":false,"foo":true}`, `{"enabled":true} {}`, strings.Repeat(" ", 1025)} {
		callBirds(t, s, "settings", 400, bad)
	}
	callBirds(t, s, "settings", 200, `{"enabled":false}`)
	if Open(env).Settings().Enabled {
		t.Fatal("lost owner preference")
	}
	callBirds(t, s, "species", 404)
	callBirds(t, s, "settings", 200, `{"enabled":true}`)
	if !Open(env).Settings().Enabled {
		t.Fatal("unexpected disable")
	}
	if err := os.WriteFile(filepath.Join(s.dir, "enabled.json"), []byte("broken"), 0600); err != nil {
		t.Fatal(err)
	}
	if Open(env).Settings().Available {
		t.Fatal("bad preference must not start sync")
	}
}
func TestHTTPValidation(t *testing.T) {
	s, _ := testGuide(t)
	for _, p := range []string{"observations?notable=1", "species?region=TH-999", "observations?lat=NaN&lng=100&radius=1", "hotspots?lat=9&lng=100&radius=51", "hotspots?lat=9&lng=100&radius=0", "hotspots?lat=9&lng=100&radius=5&region=TH", "species?lat=9&lng=100&radius=5", "species/..", "species/", "hotspots/XX", "hotspots?lat=9", "regions?a=x&a=y", "stats?days=2", "regions?q=a;b"} {
		callBirds(t, s, p, 400)
	}
	for _, p := range []string{"regions/x", "unknown", "species%2Fbad"} {
		callBirds(t, s, p, 404)
	}
	callBirds(t, s, "stats", 405, "{}")
	if len(regionList()) != 78 || !strings.Contains(callBirds(t, s, "regions", 200), "Сураттани") {
		t.Fatal("missing province")
	}
	for _, r := range []int{1, 5, 10, 50} {
		q, _ := url.ParseQuery(fmt.Sprintf("lat=9.5&lng=100&radius=%d", r))
		if _, geo, e := parseScope(q); e != nil || geo.radius != r {
			t.Fatal(q)
		}
	}
}
func TestNamesAndDates(t *testing.T) {
	values := []string{"Исправлено", "По-русски", "Таксон", "Common Kingfisher", "Alcedo atthis"}
	for i, want := range []string{"manual", "ebird", "inaturalist", "en", "scientific"} {
		n, src := display(values[0], values[1], values[2], values[3], values[4])
		if src != want || n != values[i] {
			t.Fatal(n, src)
		}
		values[i] = " "
	}
	if n, _ := display("", "Kingfisher", "Болотная птица", "", ""); n != "Болотная птица" {
		t.Fatal(n)
	}
	if n, _ := display("", "", "", "", ""); n != "" {
		t.Fatal(n)
	}
	for input, want := range map[string]string{"2026-12-31 19:15": "2026-12-31T19:15:00+07:00", "2026-12-31T19:15:00Z": "2027-01-01T02:15:00+07:00", "2027-01-01": "2027-01-01", "wrong": ""} {
		if thaiDate(input) != want {
			t.Fatal(input)
		}
	}
}
func fixtureTrip(t *testing.T, paths *[]string) roundTripFunc {
	return func(r *http.Request) (*http.Response, error) {
		if r.URL.Host != "api.ebird.org" || r.Header.Get("x-ebirdapitoken") != "test-token" || strings.Contains(r.URL.String(), "test-token") {
			t.Error("incorrect auth")
		}
		path := strings.TrimPrefix(r.URL.Path, "/v2/")
		*paths = append(*paths, path)
		q := r.URL.Query()
		today := time.Now().In(thai).Format(time.DateOnly)
		var body string
		switch path {
		case "ref/taxonomy/versions":
			body = `[{"authorityVer":2026.0,"latest":true}]`
		case "ref/taxonomy/ebird":
			if q.Get("fmt") != "json" || q.Get("cat") != "species" {
				t.Error(q)
			}
			body = `[{"speciesCode":"comkin1","sciName":"Alcedo atthis","comName":"Common Kingfisher","familyComName":"Kingfishers","familySciName":"Alcedinidae","order":"Coraciiformes","taxonOrder":12},{"speciesCode":"litegr","sciName":"Egretta garzetta","comName":"Little Egret"},{"speciesCode":"bad!"}]`
			if q.Get("locale") == "ru" {
				body = `[{"speciesCode":"comkin1","sciName":"Alcedo atthis","comName":"Зимородок","familyComName":"Зимородковые"}]`
			}
		case "ref/region/list/subnational1/TH":
			body = `[{"code":"TH-84","name":"Surat Thani"},{"code":"TH-10","name":"Bangkok"},{"code":"TH-83","name":"Phuket"}]`
		case "product/spplist/TH-84", "product/spplist/TH", "product/spplist/TH-10":
			body = `["litegr","comkin1","comkin1","unknown"]`
		case "product/spplist/TH-83":
			body = "[]"
		case "ref/hotspot/TH":
			body = `[{"locId":"L123","locName":"Chaweng Lake","subnational1Code":"TH-84","lat":9.531,"lng":100.03,"numSpeciesAllTime":86,"latestObsDt":"` + today + `"},{"locId":"L124","locName":"Ko Mat Lang","subnational1Code":"TH-84","lat":9.54,"lng":100.05},{"locId":"L125","locName":"Elsewhere","subnational1Code":"TH-10","lat":13.7,"lng":100.5},{"locId":"bad"}]`
		case "ref/hotspot/info/L123":
			body = `{"locId":"L123","isHotspot":true,"countryCode":"TH","latitude":9.531,"longitude":100.03,"name":"Chaweng Lake"}`
		case "data/obs/TH-84/recent", "data/obs/TH-84/recent/notable", "data/obs/TH-84/recent/comkin1", "data/obs/L123/recent", "data/obs/geo/recent":
			if q.Get("back") != "30" || q.Get("sppLocale") != "ru" {
				t.Error(q)
			}
			if strings.HasSuffix(path, "notable") && q.Get("detail") != "full" {
				t.Error("missing full detail")
			}
			body = `[{"locId":"L123","locName":"Chaweng Lake","speciesCode":"comkin1","obsDt":"` + today + ` 09:45","lat":9.531,"lng":100.03,"howMany":3,"obsValid":true,"subId":"private-checklist"},{"locId":"L123","speciesCode":"comkin1","obsDt":"` + today + ` 11:01","lat":9.531,"lng":100.03},{"locId":"L123","speciesCode":"litegr","obsDt":"` + today + `","locationPrivate":true,"lat":9.531,"lng":100.03}]`
		default:
			t.Errorf("unexpected fixture %s", path)
			return tripResponse(404, ""), nil
		}
		return tripResponse(200, body), nil
	}
}
func TestCatalogueToPlaceAndOfflineRestart(t *testing.T) {
	s, env := testGuide(t)
	var paths []string
	s.api.client.Transport = fixtureTrip(t, &paths)
	queue := make(chan []taxon, 3)
	if err := s.sync(t.Context(), queue); err != nil {
		t.Fatal(err)
	}
	if paths[0] != "product/spplist/TH-84" || len(<-queue) != 2 || len(<-queue) != 0 || len(<-queue) != 0 {
		t.Fatal(paths)
	}
	count := len(paths)
	if err := s.sync(t.Context(), queue); err != nil || len(paths) != count {
		t.Fatal("unnecessary sync", err)
	}
	for _, tc := range []struct{ p, expect string }{
		{"species?region=TH-83", `"species":[]`},
		{"species", "Зимородковые"},
		{"species/comkin1?region=TH-84", `"frequency":1`},
		{"observations?notable=true", `"notable":true`},
		{"observations?lat=9.53&lng=100.03&radius=1", `"count":3`},
		{"observations?lat=9.53&lng=100.03&radius=50", `"count":3`},
		{"hotspots", `"top_species":"comkin1"`},
		{"hotspots?lat=9.53&lng=100.03&radius=5", `"distance_km":0.`},
		{"hotspots/L123", `"name":"Озеро Чавенг"`},
		{"stats?days=7", `"source":"ebird"`},
	} {
		value := callBirds(t, s, tc.p, 200)
		if !strings.Contains(value, tc.expect) || strings.Contains(value, "private-checklist") || strings.Contains(value, "locationPrivate") {
			t.Fatal(tc.p, value)
		}
	}
	callBirds(t, s, "hotspots/L999", 404)
	callBirds(t, s, "species/missing", 404)
	s.stats.flush()
	reloaded := Open(env)
	reloaded.api.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) { t.Fatal("cache miss on restart"); return nil, errSource })
	if got := callBirds(t, reloaded, "species", 200); !strings.Contains(got, "Зимородок") {
		t.Fatal(got)
	}
	if got := callBirds(t, reloaded, "stats?days=1", 200); !strings.Contains(got, `"source":"ebird"`) {
		t.Fatal(got)
	}
}
func TestServiceResilience(t *testing.T) {
	for _, status := range []int{401, 403, 429, 500, 410, 404, 400, 200, 0} {
		t.Run(fmt.Sprint(status), func(t *testing.T) {
			s, _ := testGuide(t)
			calls := 0
			var logs bytes.Buffer
			before := log.Writer()
			log.SetOutput(&logs)
			defer log.SetOutput(before)
			s.api.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				calls++
				if status == 0 {
					return nil, errors.New("test-token")
				}
				if status == 429 && calls == 2 {
					return tripResponse(200, "[]"), nil
				}
				return tripResponse(status, "test-token"), nil
			})
			expect := 503
			switch status {
			case 404, 410:
				expect = 404
			case 429:
				expect = 200
			}
			callBirds(t, s, "species", expect)
			if status == 401 || status == 403 {
				callBirds(t, s, "species", 503)
				if calls != 1 || time.Until(s.api.next) < 59*time.Minute {
					t.Fatal("no cooldown")
				}
			}
			if status == 429 && calls != 2 || status == 500 && calls != 3 || status == 0 && calls != 3 || strings.Contains(logs.String(), "test-token") {
				t.Fatal("retry/leak", calls)
			}
		})
	}
}
func TestExpiredCacheAndSingleFlight(t *testing.T) {
	s, _ := testGuide(t)
	if err := save(s.dir, "obs_old", snapshot[int]{Data: 1, At: time.Now().Add(-time.Hour)}); err != nil {
		t.Fatal(err)
	}
	fail := func() (int, error) { return 0, errSource }
	if got, err := cached(t.Context(), s, "obs_old", observationTTL, fail); err != nil || !got.Stale || got.Data != 1 {
		t.Fatal(got, err)
	}
	if err := save(s.dir, "obs_old", snapshot[int]{Data: 1, At: time.Now().Add(-2 * day)}); err != nil {
		t.Fatal(err)
	}
	if _, err := cached(t.Context(), s, "obs_old", observationTTL, fail); err == nil {
		t.Fatal("stale beyond maximum")
	}
	old := time.Now().Add(-2 * day)
	if err := os.Chtimes(filepath.Join(s.dir, "obs_old.json"), old, old); err != nil {
		t.Fatal(err)
	}
	if err := save(s.dir, "not-an-observation", 42); err != nil {
		t.Fatal(err)
	}
	s.prune()
	if _, err := os.Stat(filepath.Join(s.dir, "not-an-observation.json")); err != nil {
		t.Fatal("lost unrelated data")
	}
	if _, err := os.Stat(filepath.Join(s.dir, "obs_old.json")); !os.IsNotExist(err) {
		t.Fatal("expired data not cleaned")
	}
	var n atomic.Int32
	var wg sync.WaitGroup
	for range 16 {
		wg.Go(func() {
			got, err := cached(t.Context(), s, "shared", day, func() (int, error) { n.Add(1); time.Sleep(10 * time.Millisecond); return 1, nil })
			if err != nil || got.Data != 1 {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n.Load() != 1 {
		t.Fatal(n.Load())
	}
}
func TestIndependentMediaRefresh(t *testing.T) {
	old := asset{Scientific: "Alcedo atthis", Data: MediaResult{Russian: "Зимородок", TaxonID: 10, Family: "Зимородковые", Photos: []Media{{Key: "p"}}, Recordings: []Media{{Key: "r"}}}}
	for _, photos := range []bool{false, true} {
		a := mergeAsset(old, old.Scientific, MediaResult{PhotosChecked: photos, RecordingsChecked: !photos}, errSource, time.Now())
		if a.Retry.IsZero() || len(a.Data.Photos) != map[bool]int{true: 0, false: 1}[photos] || len(a.Data.Recordings) != map[bool]int{true: 1, false: 0}[photos] {
			t.Fatal(a)
		}
	}
	if a := mergeAsset(old, "New species", MediaResult{}, errSource, time.Now()); len(a.Data.Photos) != 0 || len(a.Data.Recordings) != 0 {
		t.Fatal("borrowed media from different taxon")
	}
}
func TestBackgroundQueueAndTimers(t *testing.T) {
	s, _ := testGuide(t)
	var paths []string
	s.api.client.Transport = fixtureTrip(t, &paths)
	got := make(chan struct{}, 1)
	s.media.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		select {
		case got <- struct{}{}:
		default:
		}
		return tripResponse(200, `{"results":[]}`), nil
	})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	go func() { defer close(done); s.Run(ctx) }()
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("no background sync")
	}
	if second, err := lockBirdSync(filepath.Join(s.dir, ".sync.lock")); err == nil {
		_ = second.Close()
		t.Fatal("another writer acquired the running synchronization lock")
	}
	if err := s.set(false); err != nil {
		t.Fatal(err)
	}
	cancel()
	<-done
	next, err := lockBirdSync(filepath.Join(s.dir, ".sync.lock"))
	if err != nil {
		t.Fatal("rolling deployment could not reacquire lock after both workers exit", err)
	}
	_ = next.Close()
	if !slices.Contains(paths, "product/spplist/TH-84") {
		t.Fatal(paths)
	}
	if err := wait(ctx, time.Second); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if err := wait(t.Context(), time.Millisecond); err != nil {
		t.Fatal(err)
	}
}
