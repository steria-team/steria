package birds

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMalformedAndMissingProviderData(t *testing.T) {
	for _, tc := range []struct {
		path, upstream, body string
		status               int
	}{
		{"species", "/product/spplist/TH-84", `["../invalid"]`, 503},
		{"species", "/ref/taxonomy/ebird", "[]", 503},
		{"species", "/ref/taxonomy/ebird", "{}", 503},
		{"species", "/ref/taxonomy/versions", "[]", 200},
		{"species", "/ref/taxonomy/versions", "{}", 200},
		{"species/unknown", "/ref/taxonomy/ebird", `[{"speciesCode":"litegr","sciName":"Egretta garzetta"}]`, 404},
		{"hotspots", "/ref/hotspot/TH", `[{"locId":"foreign"}]`, 503},
		{"hotspots", "/ref/hotspot/TH", "{}", 503},
		{"hotspots/L123", "/ref/hotspot/info/L123", `{"locId":"L456","isHotspot":true}`, 404},
		{"hotspots/L123", "/data/obs/L123/recent", "{}", 200},
		{"hotspots/L123", "/ref/hotspot/info/L123", "null", 200},
		{"observations?lat=9.53&lng=100.03&radius=50", "/data/obs/geo/recent", "{}", 503},
		{"observations", "/data/obs/TH-84/recent", " null ", 503},
	} {
		t.Run(tc.path+tc.upstream, func(t *testing.T) {
			s, _ := testGuide(t)
			var paths []string
			fallback := fixtureTrip(t, &paths)
			s.api.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
				if strings.HasSuffix(r.URL.Path, tc.upstream) {
					return tripResponse(200, tc.body), nil
				}
				return fallback(r)
			})
			callBirds(t, s, tc.path, tc.status)
		})
	}
}
func TestStaleTaxonomyAndPartialDetail(t *testing.T) {
	s, _ := testGuide(t)
	old := time.Now().Add(-31 * day).UTC()
	table := taxonomy{Version: 1, Species: map[string]taxon{"comkin1": {Code: "comkin1", Scientific: "Alcedo atthis"}}}
	if err := save(s.dir, "taxonomy", snapshot[taxonomy]{Data: table, At: old}); err != nil {
		t.Fatal(err)
	}
	if err := save(s.dir, "list_TH-84", snapshot[[]string]{Data: []string{"comkin1"}, At: time.Now().Add(-8 * day)}); err != nil {
		t.Fatal(err)
	}
	s.api.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return tripResponse(503, "outage"), nil })
	got := callBirds(t, s, "species/comkin1", 200)
	for _, want := range []string{`"stale":true`, `"observations":[]`, `"hotspots":[]`, old.Format(time.RFC3339Nano), "Alcedo atthis"} {
		if !strings.Contains(got, want) {
			t.Fatal(want, got)
		}
	}
}
func TestRegionalSyncPartialFailure(t *testing.T) {
	for _, scope := range []string{"product/spplist/TH-84", "ref/taxonomy/ebird", "ref/region/list/subnational1/TH", "product/spplist/TH-83", "product/spplist/TH-10"} {
		s, _ := testGuide(t)
		var paths []string
		fallback := fixtureTrip(t, &paths)
		s.api.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			if strings.HasSuffix(r.URL.Path, scope) {
				if strings.Contains(scope, "/region/") {
					return tripResponse(200, "[]"), nil
				}
				return tripResponse(400, ""), nil
			}
			return fallback(r)
		})
		if s.sync(t.Context(), make(chan []taxon, 3)) == nil {
			t.Fatal("missed failure", scope)
		}
	}
}
func TestFrequencyUsesDistinctThaiDays(t *testing.T) {
	s, _ := testGuide(t)
	now := time.Now().In(thai)
	yesterday := tally{Day: dayIndex(now) - 1, Counts: map[string]map[string]uint32{"L123": {"comkin1": 1}, "L124": {"litegr": 1 << 29}}}
	if err := save(s.dir, "frequency", yesterday); err != nil {
		t.Fatal(err)
	}
	if counts := s.counts(); counts.Counts["L123"]["comkin1"] != 2 || counts.Counts["L124"] != nil {
		t.Fatal(counts)
	}
	s.remember(home, nil)
	s.remember(home, []Observation{
		{Code: "comkin1", LocationID: "L123", ObservedAt: now.Format(time.DateOnly)},
		{Code: "comkin1", LocationID: "L123", ObservedAt: now.Format(time.DateOnly)},
		{Code: "litegr", LocationID: "L123", ObservedAt: now.AddDate(0, 0, -30).Format(time.DateOnly)},
	})
	if c := s.counts(); c.top("L123") != "comkin1" || c.Counts["L123"]["comkin1"] != 3 || len(c.Counts["L123"]) != 1 {
		t.Fatal(c)
	}
	s.placeNames = map[string]string{"L123": "Уточнённое название"}
	if s.placeName("L123", "Original") != "Уточнённое название" || s.placeName("L345", "Chaweng Noi") != "Чавенг-Ной" {
		t.Fatal("place translation")
	}
}
func TestRetryAfterCancellationAndTelemetry(t *testing.T) {
	s, _ := testGuide(t)
	if s.api.client.CheckRedirect(nil, nil) != http.ErrUseLastResponse {
		t.Fatal("redirect followed")
	}
	for _, delay := range []string{"60", time.Now().UTC().Add(time.Minute).Format(http.TimeFormat)} {
		s.api.next = time.Time{}
		s.api.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) {
			x := tripResponse(429, "")
			x.Header.Set("Retry-After", delay)
			return x, nil
		})
		if _, err := s.list(t.Context(), home); err == nil || time.Until(s.api.next) < 50*time.Second {
			t.Fatal("ignored backoff")
		}
	}
	s.api.next = time.Now().Add(3 * time.Second)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, e := s.api.fetch(ctx, "list", "x", nil, &[]string{}, 0); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	s.api.next = time.Time{}
	if _, e := s.api.fetch(t.Context(), "list", "\n", nil, &[]string{}, 0); !errors.Is(e, errSource) {
		t.Fatal(e)
	}
	s.flights["pending"] = &flight{done: make(chan struct{})}
	if _, err := cached(ctx, s, "pending", day, func() (int, error) { panic("duplicate") }); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	hour := time.Now().Unix() / 3600
	s.stats.hours[hour-24] = map[string]counter{"ebird": {Requests: 7}}
	s.stats.hours[hour-170] = map[string]counter{"ebird": {Requests: 9}}
	s.stats.record("ebird", "list", 403, time.Second, false, 0)
	a, b := s.stats.totals(1), s.stats.totals(7)
	if len(a) != 1 || len(b) != 1 || a[0].Limited != 2 || a[0].Denied != 1 || b[0].Requests != a[0].Requests+7 {
		t.Fatal(a, b)
	}
}
func TestAtomicWriteFailureAndAssetReload(t *testing.T) {
	s, env := testGuide(t)
	if err := save(s.dir, "invalid", make(chan bool)); err == nil {
		t.Fatal("invalid JSON saved")
	}
	if err := save(s.dir, "asset_comkin1", asset{Scientific: "Alcedo atthis", Checked: time.Now(), Data: MediaResult{Russian: "Зимородок"}}); err != nil {
		t.Fatal(err)
	}
	next := Open(env)
	if next.assets["comkin1"].Data.Russian != "Зимородок" {
		t.Fatal("asset lost")
	}
	tax := taxon{Code: "comkin1", Scientific: "Alcedo atthis"}
	next.syncAsset(t.Context(), tax)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.syncAsset(ctx, tax)
	if len(s.assets) > 0 {
		t.Fatal("cancelled update persisted")
	}
	if err := save(s.dir, "placeholder", true); err != nil {
		t.Fatal(err)
	}
	broken := filepath.Join(s.dir, "placeholder.json")
	s.dir = broken
	if err := s.set(false); err == nil || !s.Settings().Enabled {
		t.Fatal("uncommitted toggle")
	}
	if Open(func(k string) string {
		if k == "PICTURES_DIR" {
			return broken
		}
		if k == "EBIRD_API_KEY" {
			return "key"
		}
		return ""
	}).Settings().Available {
		t.Fatal("unusable store activated")
	}
	s.media.client.Transport = roundTripFunc(func(r *http.Request) (*http.Response, error) { return tripResponse(200, `{"results":[]}`), nil })
	s.syncAsset(t.Context(), tax)
	if len(s.assets) != 0 {
		t.Fatal("exposed uncommitted media")
	}
	if _, err := os.Stat(broken); err != nil {
		t.Fatal(err)
	}
}
func TestPhotoPreviewProjection(t *testing.T) {
	s, _ := testGuide(t)
	fixtureMediaWithBucket(t, s)
	photo := Media{Source: "iNaturalist", License: "CC BY", Author: "Fixture", SourceURL: "https://www.inaturalist.org/photos/123", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", URL: "https://static.inaturalist.org/photos/123/medium.jpg"}
	recording := Media{Source: "xeno-canto", License: "CC BY 4.0", Author: "Fixture", SourceURL: "https://xeno-canto.org/123", LicenseURL: "https://creativecommons.org/licenses/by/4.0/", Key: "birds/v1/test"}
	result := MediaResult{Photos: []Media{photo, photo}, Recordings: []Media{recording}}
	tax := taxon{Code: "comkin1", Scientific: "Alcedo atthis"}
	if row := s.project(tax, result, false); len(row.Photos) != 1 || !row.HasAudio || len(row.Recordings) != 0 {
		t.Fatal("bad preview")
	}
	if row := s.project(tax, result, true); len(row.Photos) != 2 || len(row.Recordings) != 1 || row.Recordings[0].Key != "" || !strings.HasPrefix(row.Recordings[0].URL, "https://fixture.invalid/") {
		t.Fatal("bad detail")
	}
}

func TestObservationIdentityBoundToRequest(t *testing.T) {
	s, _ := testGuide(t)
	s.api.client.Transport = roundTripFunc(func(*http.Request) (*http.Response, error) {
		return tripResponse(200, `[{"locId":"L151","speciesCode":"litegr","obsDt":"2027-01-01","lat":9.531,"lng":100.03}]`), nil
	})
	for _, scope := range [][2]string{{"TH-84", "comkin1"}, {"L123", ""}} {
		rows, err := s.observations(t.Context(), scope[0], scope[1], nil, false)
		if err != nil || len(rows.Data) != 0 {
			t.Fatal("another place/species was attached", rows, err)
		}
	}
}
