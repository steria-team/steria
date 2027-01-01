package httpapi

import (
	"bytes"
	"context"
	"crypto/hkdf"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/aiauto"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/pictures"
)

func TestGuestReadsSwitch(t *testing.T) {
	for _, tc := range []struct {
		flag, off, ownerOff string
		guests, open        bool
	}{
		{"", "", "", true, false}, {"true", "", "", true, false}, {"true", "false", "", true, false},
		{"false", "", "", false, false}, {"TRUE", "", "", false, false},
		{"", "true", "", false, false}, {"true", "TRUE", "", false, false},
		// The emergency mode of the owner works whatever the guest flags say.
		{"", "", "true", false, true}, {"false", "", "true", false, true}, {"true", "true", "true", false, true},
	} {
		t.Run(fmt.Sprintf("%s/%s/%s", tc.flag, tc.off, tc.ownerOff), func(t *testing.T) {
			t.Setenv("PUBLIC_READ_ONLY_ENABLED", tc.flag)
			t.Setenv("PUBLIC_READ_ONLY_EMERGENCY_OFF", tc.off)
			t.Setenv("OWNER_ONLY_EMERGENCY_OFF", tc.ownerOff)
			if guestReadsEnabled() != tc.guests {
				t.Fatal("wrong mode")
			}
			idx, e := loadHouses()
			if e != nil {
				t.Fatal(e)
			}
			s := localVisitors(t)
			app := NewOwnerOnlyDefault(idx, nil, nil, nil, "", s)
			want := 401
			if tc.open {
				want = 200
			}
			if r := request(app, "GET", "/v1/suggest?q=x", ""); r.Code != want {
				t.Fatal("no sign-in", r.Code, r.Body)
			}
			want = 403
			if tc.guests || tc.open {
				want = 200
			}
			if r := sessionRequest(app, "GET", "/v1/suggest?q=x", visitorSession(t, s, "visitor")); r.Code != want {
				t.Fatal("guest", r.Code, r.Body)
			}
			if r := request(app, "GET", "/v1/auth", ""); strings.Contains(r.Body.String(), `"guest_read_only":true`) != tc.guests {
				t.Fatal(r.Body)
			}
		})
	}
	if r := request(NewOwnerOnlyDefault(nil, nil, nil, nil, "", nil), "GET", "/v1/cities", ""); r.Code != 401 {
		t.Fatal(r.Code, r.Body)
	}
}

// Anybody from Yandex may sign in and read; nobody else, and only the owner
// stays the owner.
func TestGuestSignIn(t *testing.T) {
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	defer func() { http.DefaultTransport = original }()
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	s, e := auth.New([]auth.Provider{auth.Yandex("id", "secret"), auth.Google("id", "other")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	app := newAPIMode(idx, nil, nil, nil, "", s, true, true)
	sum := sha256.Sum256([]byte("verifier"))
	challenge := base64.RawURLEncoding.EncodeToString(sum[:])
	if w := request(app, "GET", "/v1/auth/start?provider=google&challenge="+challenge, ""); w.Code != 400 {
		t.Fatal("another provider offered", w.Code)
	}
	query := func(w *httptest.ResponseRecorder) url.Values {
		u, e := url.Parse(w.Header().Get("Location"))
		if e != nil || w.Code != 302 {
			t.Fatal(w.Code, e)
		}
		return u.Query()
	}
	google, e := s.Start("google", challenge)
	if e != nil {
		t.Fatal(e)
	}
	u, _ := url.Parse(google)
	if q := query(request(app, "GET", CallbackPath+"?code=visitor&state="+url.QueryEscape(u.Query().Get("state")), "")); q.Get("signin") != "" {
		t.Fatal("signed in past Yandex", q)
	}
	for _, person := range []string{"visitor", "owner"} {
		start := query(request(app, "GET", "/v1/auth/start?provider=yandex&challenge="+challenge, ""))
		back := query(request(app, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(start.Get("state")), ""))
		body, _ := json.Marshal(map[string]string{"ticket": back.Get("signin"), "verifier": "verifier"})
		var got struct{ Session string }
		w := request(app, "POST", "/v1/auth/session", string(body))
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil {
			t.Fatal(person, w.Code, w.Body)
		}
		want := 403
		if person == "owner" {
			want = 200
		}
		if w = sessionRequest(app, "GET", "/v1/auth/owner", got.Session); w.Code != want {
			t.Fatal(person, w.Code)
		}
		if w = sessionRequest(app, "GET", "/v1/suggest?q=x", got.Session); w.Code != 200 {
			t.Fatal(person, w.Code, w.Body)
		}
	}
}

// The owner keeps a free disk reader however many guests look at the map.
func TestGuestReadsDoNotStarveOwner(t *testing.T) {
	wait := guestSlotWait
	guestSlotWait = 20 * time.Millisecond
	defer func() { guestSlotWait = wait }()
	s := localVisitors(t)
	owner, visitor := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	busy, release := make(chan struct{}, guestReadSlots), make(chan struct{})
	local := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		busy <- struct{}{}
		<-release
		fmt.Fprint(w, `{"suggestions":[]}`)
	})
	private := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(299) })
	app := guestReadHandler(local, private, s, nil)
	var done sync.WaitGroup
	for range guestReadSlots {
		done.Add(1)
		go func() {
			defer done.Done()
			if w := sessionRequest(app, "GET", "/v1/suggest", visitor); w.Code != 200 {
				t.Error(w.Code, w.Body)
			}
		}()
	}
	for range guestReadSlots {
		<-busy
	}
	if w := sessionRequest(app, "GET", "/v1/suggest", visitor); w.Code != 503 || w.Header().Get("Retry-After") == "" {
		t.Error("no limit", w.Code, w.Header())
	}
	if w := sessionRequest(app, "GET", "/v1/suggest", owner); w.Code != 299 {
		t.Error("the owner waits for guests", w.Code)
	}
	close(release)
	done.Wait()
}

// A guest gets the photo and the finished drawings the owner has, by reading
// only: nothing is started and an unfinished drawing does not exist for them.
func TestGuestPictures(t *testing.T) {
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	h, ok := idx.Find("Невский 28")
	if !ok || h.Photo == nil {
		t.Fatal("fixture house")
	}
	original := http.DefaultTransport
	defer func() { http.DefaultTransport = original }()
	s := localVisitors(t)
	visitor := visitorSession(t, s, "visitor")
	http.DefaultTransport = publicTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.Hostname() != "upload.wikimedia.org" && r.URL.Hostname() != "thumb.wikimedia.org" && r.URL.Hostname() != "commons.wikimedia.org" {
			t.Error("not Commons", r.URL)
		}
		return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"image/jpeg"}}, Body: io.NopCloser(strings.NewReader("photo"))}, nil
	})
	illustrator := &fakeIllustrator{picture: pictures.Picture{Status: pictures.Ready, File: []byte("drawing")}}
	app := newAPIMode(idx, illustrator, nil, nil, "", s, true, true)
	for path, want := range map[string]string{h.Photo.URL: "photo", illustrationPath + h.ID(): "drawing"} {
		if w := sessionRequest(app, "GET", path, visitor); w.Code != 200 || w.Body.String() != want || w.Header().Get("Content-Type") != "image/jpeg" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") {
			t.Fatal(path, w.Code, w.Header(), w.Body)
		}
		if w := sessionRequest(app, "HEAD", path, visitor); w.Code != 200 || w.Body.Len() != 0 {
			t.Fatal(path, w.Code)
		}
		if w := request(app, "GET", path, ""); w.Code != 401 {
			t.Fatal("open without sign-in", path, w.Code)
		}
	}
	card := sessionRequest(app, "GET", "/v1/house?address="+url.QueryEscape(h.Address), visitor).Body.String()
	if !strings.Contains(card, `"photo":{"url":"`+h.Photo.URL) || !strings.Contains(card, `"illustration":"`) {
		t.Fatal("card without pictures", card)
	}
	for _, status := range []pictures.Status{pictures.Absent, pictures.Drawing, pictures.Failed} {
		illustrator.picture = pictures.Picture{Status: status}
		if w := sessionRequest(app, "GET", illustrationPath+h.ID(), visitor); w.Code != 404 && w.Code != 502 {
			t.Fatal(status, w.Code)
		}
	}
	if illustrator.started != 0 {
		t.Fatal("a guest started a drawing")
	}
}

func TestPublicRouteOpenAPIMatrix(t *testing.T) {
	raw, err := os.ReadFile("../../openapi.yml")
	if err != nil {
		t.Fatal(err)
	}
	s := localVisitors(t)
	owner, visitor := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	allowed := map[string]bool{}
	for _, p := range strings.Fields("/v1/cities /v1/city/houses /v1/map/features /v1/osm/search /v1/feature/{id}/osm /v1/building-research/{id} /v1/feature/{id} /v1/house/id/{id} /v1/house /v1/house/nearby /v1/architect /v1/architect/biography /v1/suggest /v1/photo/{id} /v1/illustration/{id} /v1/illustration/{id}/beta /v1/illustration/{id}/approximate /v1/purpose/{id}") {
		allowed[p] = true
	}
	bootstrap := map[string]bool{"/test": true, "/v1/version": true, "/v1/auth": true, "/v1/auth/owner": true, "/v1/auth/start": true, "/v1/auth/callback": true}
	var local, private int
	app := guestReadHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { local++; w.WriteHeader(503) }), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { private++; w.WriteHeader(299) }), s, nil)
	pathPattern := regexp.MustCompile(`^  (/[^:]*):$`)
	methodPattern := regexp.MustCompile(`^    (get|post|put|patch|delete|head|options):$`)
	replace := regexp.MustCompile(`\{[^}]+\}`)
	var path string
	total := 0
	for _, line := range strings.Split(string(raw), "\n") {
		if p := pathPattern.FindStringSubmatch(line); p != nil {
			path = p[1]
			continue
		}
		m := methodPattern.FindStringSubmatch(line)
		if m == nil || path == "" {
			continue
		}
		method := strings.ToUpper(m[1])
		actual := replace.ReplaceAllString(path, "0123456789abcdef")
		if path == "/v1/auth/callback" {
			actual = CallbackPath
		}
		total++
		for _, role := range []struct {
			token          string
			owner, visitor bool
		}{{"", false, false}, {visitor, false, true}, {owner, true, false}} {
			local, private = 0, 0
			var r *httptest.ResponseRecorder
			if role.token == "" {
				r = request(app, method, actual, "")
			} else {
				r = sessionRequest(app, method, actual, role.token)
			}
			boot := (method == "GET" && bootstrap[path]) || (method == "POST" && path == "/v1/auth/session") || method == "OPTIONS"
			if role.owner || boot {
				if private != 1 || local != 0 || r.Code != 299 {
					t.Fatalf("%s %s owner/bootstrap %d %d %d", method, path, r.Code, local, private)
				}
				continue
			}
			if method == "GET" && allowed[path] && role.visitor {
				if local != 1 || private != 0 || (r.Code != 503 && r.Code != 204 && r.Code != 404) {
					t.Fatal(path, r.Code, local, private)
				}
			} else {
				want := 401
				if role.visitor {
					want = 403
				}
				if r.Code != want || local != 0 || private != 0 {
					t.Fatalf("%s %s %d != %d", method, path, r.Code, want)
				}
			}
		}
	}
	if total < 60 {
		t.Fatal("incomplete matrix", total)
	}
}

func TestPublicGatewayAdversarial(t *testing.T) {
	s := localVisitors(t)
	v := visitorSession(t, s, "visitor")
	expiredPayload := base64.RawURLEncoding.EncodeToString([]byte(`{"u":"visitor","e":1}`))
	key, e := hkdf.Key(sha256.New, []byte("fixture-secret"), nil, "steria sign-in v1", 32)
	if e != nil {
		t.Fatal(e)
	}
	mac := hmac.New(sha256.New, key)
	mac.Write([]byte("session\n" + expiredPayload))
	expired := expiredPayload + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
	calls := 0
	local := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if len(r.Header) != 0 || r.Method != "GET" || r.Body != http.NoBody {
			t.Fatal("credential/intent passed to local handler", r.Header, r.Method)
		}
		w.Header().Set("X-Data-Attribution", "fixture credit")
		w.Header().Set("Set-Cookie", "secret=123")
		w.Header().Set("X-Private", "secret")
		w.Header().Set("Cache-Control", "public,max-age=900")
		fmt.Fprint(w, `{"suggestions":[{"title":"Fixture House","type":"house","name":"Fixture","feature_id":"msk-osm-way-1","owner_secret":"secret"}],"trace":"secret"}`)
	})
	strict := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("unexpected private dispatch") })
	app := guestReadHandler(local, strict, s, nil)
	for _, tc := range []struct {
		path, method, body string
		headers            map[string][]string
		code               int
	}{
		{"/v1/suggest?city=msk&q=Fixture", "GET", "", map[string][]string{"Authorization": {"Bearer " + v}, "Cookie": {"secret"}, "X-Steria-Intent": {"paid"}}, 200},
		{"/v1/suggest", "HEAD", "", nil, 200},
		{"/v1/suggest?city=msk&city=spb", "GET", "", nil, 400},
		{"/v1/suggest?token=secret", "GET", "", nil, 400},
		{"/v1/suggest?session_token=secret", "GET", "", nil, 400},
		{"/v1/suggest?x=1", "GET", "", nil, 400},
		{"/v1/suggest?city=x;y=y", "GET", "", nil, 400},
		{"/v1/suggest", "GET", "x", nil, 400},
		{"/v1/suggest", "GET", "", map[string][]string{"X-HTTP-Method-Override": {"POST"}}, 400},
		{"/v1/suggest", "GET", "", map[string][]string{"Authorization": {"Bearer " + v, "Bearer " + v}}, 401},
		{"/v1/suggest", "GET", "", map[string][]string{"Authorization": {"Bearer " + expired}}, 401},
		{"/v1/suggest", "GET", "", map[string][]string{"Authorization": {"Bearer invalid"}}, 401},
		{"/v1/%73uggest", "GET", "", nil, 403},
		{"/v1/../v1/suggest", "GET", "", nil, 403},
		{"/v1/suggest/", "GET", "", nil, 403},
		{"/v1/feature/a%2fb", "GET", "", nil, 403},
		{"/v1/suggest", "POST", "", nil, 403},
	} {
		before := calls
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		if tc.headers["Authorization"] == nil {
			r.Header.Set("Authorization", "Bearer "+v)
		}
		for k, v := range tc.headers {
			for _, value := range v {
				r.Header.Add(k, value)
			}
		}
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.code || strings.Contains(w.Body.String(), "secret") || w.Header().Get("Set-Cookie") != "" || w.Header().Get("X-Private") != "" || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") || !strings.Contains(w.Header().Get("Vary"), "Authorization") {
			t.Fatal(tc.path, w.Code, w.Header(), w.Body)
		}
		if tc.code == 200 {
			if calls != before+1 || w.Header().Get("X-Data-Attribution") != "fixture credit" {
				t.Fatal("missing dispatch or attribution")
			}
			if tc.method == "HEAD" && w.Body.Len() != 0 {
				t.Fatal("HEAD body")
			}
		} else if calls != before {
			t.Fatal("unexpected dispatch")
		}
	}
	for _, code := range []int{200, 202, 204, 400, 404, 429, 500, 502, 503} {
		app := guestReadHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(code)
			fmt.Fprint(w, "private diagnostic secret")
		}), strict, s, nil)
		w := sessionRequest(app, "GET", "/v1/purpose/a", v)
		if strings.Contains(w.Body.String(), "secret") || w.Code < 200 || w.Code == 200 {
			t.Fatal(code, w.Code, w.Body)
		}
	}
	capture := &publicCapture{header: make(http.Header)}
	if _, e := capture.Write(bytes.Repeat([]byte{'x'}, publicResponseMax+1)); e == nil || !capture.overflow || capture.body.Len() != 0 {
		t.Fatal("unbounded response")
	}
	app = guestReadHandler(nil, strict, s, nil)
	if w := sessionRequest(app, "GET", "/v1/suggest", v); w.Code != 503 {
		t.Fatal(w.Code, w.Body)
	}
	w := httptest.NewRecorder()
	writePublicJSON(w, httptest.NewRequest("GET", "/", nil), 200, make(chan int))
	if w.Code != 503 {
		t.Fatal(w.Code)
	}
}

func TestPublicActualMetroReads(t *testing.T) {
	dir := metroPacks(t)
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	s := localVisitors(t)
	owner, visitor := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	original := http.DefaultTransport
	calls := 0
	http.DefaultTransport = publicTransport(func(r *http.Request) (*http.Response, error) { calls++; return nil, fmt.Errorf("unexpected provider") })
	defer func() { http.DefaultTransport = original }()
	app := newAPIMode(nil, nil, nil, nil, "", s, true, true, m)
	for _, p := range []string{"/v1/cities", "/v1/map/features?city=bangkok&bbox=100.50,13.72,100.53,13.74&zoom=17", "/v1/feature/bangkok-osm-way-1?city=bangkok", "/v1/feature/bangkok-osm-way-1/osm?city=bangkok", "/v1/osm/search?city=bangkok&q=River", "/v1/house?city=msk&address=1+Market+Street", "/v1/building-research/msk-osm-way-1?city=msk", "/v1/suggest?city=msk&q=Market"} {
		g := request(app, "GET", p, "")
		if g.Code != 401 {
			t.Fatal("open without sign-in", p, g.Code)
		}
		o := sessionRequest(app, "GET", p, owner)
		v := sessionRequest(app, "GET", p, visitor)
		if o.Code != 200 || v.Code != 200 {
			t.Fatalf("%s owner=%d guest=%d body=%s", p, o.Code, v.Code, v.Body)
		}
		if !json.Valid(v.Body.Bytes()) || strings.Contains(v.Body.String(), "photo_reference") || strings.Contains(v.Body.String(), "trace") || strings.Contains(v.Body.String(), "quota") {
			t.Fatal(p, v.Body)
		}
	}
	for _, p := range []string{"/v1/feature/bangkok-osm-way-1/research?city=bangkok", "/v1/building-research/msk-osm-way-1/entry?city=msk", "/v1/admin/card-auto-budget/settings", "/v1/illustration/0123456789abcdef"} {
		for _, tok := range []string{"", visitor} {
			var w *httptest.ResponseRecorder
			if tok == "" {
				w = request(app, "POST", p, "")
			} else {
				w = sessionRequest(app, "POST", p, tok)
			}
			if w.Code != 401 && w.Code != 403 {
				t.Fatal(p, w.Code, w.Body)
			}
		}
	}
	for _, p := range []string{"/v1/photo/0123456789abcdef", "/v1/illustration/0123456789abcdef", "/v1/illustration/0123456789abcdef/beta", "/v1/illustration/0123456789abcdef/approximate"} {
		if w := sessionRequest(app, "GET", p, visitor); w.Code != 404 {
			t.Fatal(p, w.Code)
		}
	}
	if calls != 0 {
		t.Fatal("provider called", calls)
	}
}

type publicTransport func(*http.Request) (*http.Response, error)

func (f publicTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestPublicNonemptyLargeMapAndFeed(t *testing.T) {
	dir := t.TempDir()
	features := []citymap.Feature{}
	records := []map[string]any{}
	for i := 1; i <= 530; i++ {
		x, y := 37.61+float64(i%30)*.0002, 55.75+float64(i/30)*.0002
		id := fmt.Sprintf("msk-osm-way-%d", 900000000+i)
		coords := fmt.Sprintf("[[[%.6f,%.6f],[%.6f,%.6f],[%.6f,%.6f],[%.6f,%.6f],[%.6f,%.6f]]]", x, y, x+.0001, y, x+.0001, y+.0001, x, y+.0001, x, y)
		features = append(features, citymap.Feature{Type: "Feature", ID: id, Geometry: citymap.Geometry{Type: "Polygon", Coordinates: json.RawMessage(coords)}, Properties: citymap.Properties{Address: fmt.Sprintf("%d Fixture Street", i), Source: "OpenStreetMap", SourceURL: fmt.Sprintf("https://www.openstreetmap.org/way/%d", 900000000+i)}})
		if i <= 120 {
			records = append(records, map[string]any{"feature_id": id, "source_fid": i, "match": "exact_address_geometry", "iou": .95, "r_years_string": "1920", "year_precision": "year"})
		}
	}
	raw, e := json.Marshal(citymap.FeatureCollection{Type: "FeatureCollection", Features: features})
	if e != nil {
		t.Fatal(e)
	}
	side, e := json.Marshal(map[string]any{"version": 1, "city": "msk", "source": "how-old-is-this.house", "source_url": "https://kontikimaps.ru/how-old/cities250/datasets/", "license": "ODbL-1.0", "attribution": "© how-old-is-this.house, 2024", "dataset_snapshot": "2023-11-18", "footprints_sha256": fmt.Sprintf("%x", sha256.Sum256(raw)), "records": records})
	if e != nil {
		t.Fatal(e)
	}
	if e = citymap.BuildMetroPack(citymap.PackBuildOptions{City: "msk", Input: writeFixture(t, dir, "msk.geojson", string(raw)), OutputDir: dir, Snapshot: "2026-12-29T00:11:00Z", HOITH: writeFixture(t, dir, "history.json", string(side))}); e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	s := localVisitors(t)
	visitor := visitorSession(t, s, "visitor")
	app := newAPIMode(nil, nil, nil, nil, "", s, true, true, m)
	r := sessionRequest(app, "GET", "/v1/map/features?city=msk&bbox=37.60,55.74,37.64,55.78&zoom=17", visitor)
	f := readAPIResponse[citymap.FeatureCollection](t, r, 200)
	if len(f.Features) < 400 {
		t.Fatal("map response unexpectedly empty/small", len(f.Features), f.Truncated)
	}
	r = sessionRequest(app, "GET", "/v1/city/houses?city=msk&limit=100", visitor)
	var feed struct {
		Houses []publicHouseDTO
		Total  int
	}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &feed) != nil || len(feed.Houses) != 100 || feed.Total != 120 {
		t.Fatalf("nonempty feed expected: status=%d rows=%d total=%d response=%.500s", r.Code, len(feed.Houses), feed.Total, r.Body.String())
	}
	if len(feed.Houses[0].BuildingFacts) == 0 {
		t.Fatal("lost known facts")
	}
	t.Logf("map polygons=%d; feed rows=%d/%d; map response and catalog nonempty", len(f.Features), len(feed.Houses), feed.Total)
}

func TestPublicBoundedRecorderRejectsOversize(t *testing.T) {
	never := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Fatal("private dispatch") })
	oversized := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(bytes.Repeat([]byte{'x'}, publicResponseMax+1))
	})
	s := localVisitors(t)
	app := guestReadHandler(oversized, never, s, nil)
	w := sessionRequest(app, "GET", "/v1/cities", visitorSession(t, s, "visitor"))
	if w.Code != 503 || w.Body.Len() > 500 {
		t.Fatal(w.Code, w.Body.Len())
	}
}

func TestPublicReadNoProviderOrDurableWrites(t *testing.T) {
	dir := metroPacks(t)
	journal := t.TempDir()
	idx, e := loadHouses()
	if e != nil {
		t.Fatal(e)
	}
	m, e := citymap.Load("", idx)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableMetropolises(dir); e != nil {
		t.Fatal(e)
	}
	guard, e := aiauto.Open(journal, true, true)
	if e != nil {
		t.Fatal(e)
	}
	defer guard.Close()
	m.SetAutoAIGuard(guard)
	var free, paid, legacy, network atomic.Int32
	m.SetUnifiedFreeProvider(func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		free.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected free provider")
	})
	if e = m.EnableFullResearch(journal, 1, 1, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		legacy.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected legacy provider")
	}); e != nil {
		t.Fatal(e)
	}
	if e = m.EnableUnifiedResearch(journal, 5, 10, 200000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		paid.Add(1)
		return citymap.ResearchResult{}, fmt.Errorf("unexpected paid provider")
	}); e != nil {
		t.Fatal(e)
	}
	s := localVisitors(t)
	owner, visitor := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	original := http.DefaultTransport
	http.DefaultTransport = publicTransport(func(*http.Request) (*http.Response, error) {
		network.Add(1)
		return nil, fmt.Errorf("network forbidden")
	})
	defer func() { http.DefaultTransport = original }()
	snapshot := func() map[string]string {
		out := map[string]string{}
		e := filepath.WalkDir(journal, func(p string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				return nil
			}
			raw, e := os.ReadFile(p)
			if e != nil {
				return e
			}
			out[p] = fmt.Sprintf("%x", sha256.Sum256(raw))
			return nil
		})
		if e != nil {
			t.Fatal(e)
		}
		return out
	}
	before := snapshot()
	illustrator := &fakeIllustrator{picture: pictures.Picture{Status: pictures.Absent}}
	purposes := &fakePurposes{status: pictures.Absent}
	biographer := &fakeBiographer{now: pictures.Absent}
	app := newAPIMode(idx, illustrator, biographer, purposes, "", s, true, true, m)
	h, ok := idx.Find("Невский 28")
	if !ok {
		t.Fatal("existing frozen SPB catalog row missing")
	}
	housePath := "/v1/house?city=spb&address=" + url.QueryEscape(h.Address)
	for _, path := range []string{housePath, "/v1/house/id/" + h.ID() + "?city=spb", "/v1/purpose/" + h.ID(), "/v1/architect/biography?city=spb&name=" + url.QueryEscape("Сюзор П. Ю."), "/v1/building-research/msk-osm-way-1?city=msk", "/v1/feature/msk-osm-way-1?city=msk", "/v1/city/houses?city=msk&limit=100"} {
		for _, token := range []string{"", visitor} {
			var w *httptest.ResponseRecorder
			if token == "" {
				w = request(app, "GET", path, "")
			} else {
				w = sessionRequest(app, "GET", path, token)
			}
			if token == "" && w.Code != 401 || token != "" && w.Code != 200 && w.Code != 204 && w.Code != 404 {
				t.Fatal(path, w.Code, w.Body)
			}
			if strings.Contains(w.Body.String(), `"photo_reference"`) {
				t.Fatal("owner evidence exposed", path, w.Body)
			}
		}
	}
	for _, path := range []string{"/v1/building-research/msk-osm-way-1/entry?city=msk", "/v1/building-research/msk-osm-way-1?city=msk", "/v1/feature/msk-osm-way-1/research?city=msk", "/v1/feature/msk-osm-way-1/photo?city=msk", "/v1/purpose/" + h.ID(), "/v1/illustration/" + h.ID(), "/v1/architect/biography?city=spb&name=" + url.QueryEscape("Сюзор П. Ю."), "/v1/admin/card-auto-budget/settings"} {
		for _, token := range []string{"", visitor} {
			r := httptest.NewRequest("POST", path, strings.NewReader("{}"))
			r.Header.Set("X-Steria-Intent", "paid")
			if token != "" {
				r.Header.Set("Authorization", "Bearer "+token)
			}
			w := httptest.NewRecorder()
			app.ServeHTTP(w, r)
			want := 401
			if token != "" {
				want = 403
			}
			if w.Code != want {
				t.Fatal(path, w.Code, w.Body)
			}
		}
	}
	if free.Load() != 0 || paid.Load() != 0 || legacy.Load() != 0 || network.Load() != 0 || illustrator.started != 0 || purposes.started != 0 || biographer.started != 0 || !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("guest caused work", free.Load(), paid.Load(), legacy.Load(), network.Load(), illustrator, purposes, biographer, before, snapshot())
	}
	ownerCard := sessionRequest(app, "GET", housePath, owner)
	if ownerCard.Code != 200 || !strings.Contains(ownerCard.Body.String(), `"photo"`) || !strings.Contains(ownerCard.Body.String(), `"illustration"`) {
		t.Fatal("owner projection unexpectedly changed", ownerCard.Code, ownerCard.Body)
	}
	guestAgain := sessionRequest(app, "GET", housePath, visitor)
	if guestAgain.Code != 200 || !strings.Contains(guestAgain.Body.String(), `"photo"`) || strings.Contains(guestAgain.Body.String(), `"photo_reference"`) {
		t.Fatal("cross-role cache", guestAgain.Code, guestAgain.Body)
	}
}

func TestPublicRollbackAndHeadOptionsMatrix(t *testing.T) {
	s := localVisitors(t)
	owner, visitor := visitorSession(t, s, "owner"), visitorSession(t, s, "visitor")
	t.Setenv("PUBLIC_READ_ONLY_ENABLED", "true")
	t.Setenv("PUBLIC_READ_ONLY_EMERGENCY_OFF", "TRUE")
	app := NewOwnerOnlyDefault(nil, nil, nil, nil, "", s)
	if w := request(app, "GET", "/v1/cities", ""); w.Code != 401 {
		t.Fatal("unsafe compatibility rollback", w.Code)
	}
	for _, path := range []string{"/v1/suggest?session_token=secret", "/v1/suggest?%73ession=secret", "/v1/suggest?bad=x;y=z", "/v1/auth/start?state=x&state=y", "/v1/auth/session?token=secret", "/v1/auth?session_token=secret"} {
		if w := sessionRequest(app, "GET", path, owner); w.Code != 400 {
			t.Fatal("unsafe owner query", path, w.Code, w.Body)
		}
	}
	// Validate bootstrap without calling OAuth provider, malformed state/code
	// fails before dispatch; standard code and state remain allowed.
	if queryCredentials(httptest.NewRequest("GET", CallbackPath+"?code=abc&state=def", nil)) {
		t.Fatal("normal OAuth parameters blocked")
	}
	for _, path := range []string{CallbackPath + "?code=one&code=two", CallbackPath + "?state=a&state=b", CallbackPath + "?session_token=x"} {
		if !queryCredentials(httptest.NewRequest("GET", path, nil)) {
			t.Fatal("bad OAuth query accepted")
		}
	}
	rows, e := os.ReadFile("../../openapi.yml")
	if e != nil {
		t.Fatal(e)
	}
	pathRE := regexp.MustCompile(`(?m)^  (/[^:]*):$`)
	paths := pathRE.FindAllStringSubmatch(string(rows), -1)
	local, priv := 0, 0
	gateway := guestReadHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { local++; w.WriteHeader(404) }), http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { priv++; w.WriteHeader(299) }), s, nil)
	replace := regexp.MustCompile(`\{[^}]+\}`)
	for _, row := range paths {
		p := replace.ReplaceAllString(row[1], "0123456789abcdef")
		for _, role := range []struct {
			token                   string
			owner, invalid, visitor bool
		}{{"", false, false, false}, {owner, true, false, false}, {visitor, false, false, true}, {"invalid", false, true, false}} {
			for _, method := range []string{"HEAD", "OPTIONS"} {
				r := httptest.NewRequest(method, p, nil)
				if role.token != "" {
					r.Header.Set("Authorization", "Bearer "+role.token)
				}
				local, priv = 0, 0
				w := httptest.NewRecorder()
				gateway.ServeHTTP(w, r)
				_, safe := publicRoute(r)
				boot := publicOwnerRoute(r)
				switch {
				case method == "OPTIONS" || role.owner || boot:
					if priv != 1 || local != 0 || w.Code != 299 {
						t.Fatal(p, method, w.Code, priv, local)
					}
				case safe && role.visitor:
					if w.Code != 404 || priv != 0 {
						t.Fatal(p, method, w.Code, priv, local)
					}
				default:
					want := 401
					if role.visitor {
						want = 403
					}
					if w.Code != want || local != 0 || priv != 0 {
						t.Fatal(p, method, w.Code, want)
					}
				}
			}
		}
	}
}

func TestPublicAbsentProjectionHonestStatus(t *testing.T) {
	s := localVisitors(t)
	visitor := visitorSession(t, s, "visitor")
	private := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Fatal("unexpected private invocation") })
	local := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v1/house" {
			w.WriteHeader(500)
			fmt.Fprint(w, "private input")
			return
		}
		fmt.Fprint(w, `{"now":"private@internal.local","text":"","ai":true,"sources":["https://private.local/"]}`)
	})
	app := guestReadHandler(local, private, s, nil)
	if w := sessionRequest(app, "GET", "/v1/house?city=spb&address=missing", visitor); w.Code != 404 || strings.Contains(w.Body.String(), "private input") {
		t.Fatal(w.Code, w.Body)
	}
	if w := sessionRequest(app, "GET", "/v1/cities", visitor); w.Code != 503 {
		t.Fatal("invalid public data", w.Code, w.Body)
	}
	for _, p := range []string{"/v1/purpose/123", "/v1/architect/biography?name=Fixture"} {
		if w := sessionRequest(app, "GET", p, visitor); w.Code != 204 || w.Body.Len() != 0 {
			t.Fatal(w.Code, w.Body)
		}
	}
}
