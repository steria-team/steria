package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type fakeIllustrator struct {
	picture pictures.Picture
	story   *pictures.Story
	calls   int
	started int
	resets  int

	followers []string
	orders    map[string][]pictures.Order
}

func (fake *fakeIllustrator) Start(houses.House, string, bool) (pictures.Picture, error) {
	fake.started++
	if fake.picture.Status == pictures.Absent {
		return pictures.Picture{Status: pictures.Drawing, Stage: pictures.Queued}, nil
	}
	return fake.picture, nil
}

func (fake *fakeIllustrator) Look(houses.House) (pictures.Picture, error) {
	fake.calls++
	return fake.picture, nil
}

func (fake *fakeIllustrator) Story(houses.House) (*pictures.Story, error) { return fake.story, nil }

func (fake *fakeIllustrator) Follow(_ houses.House, user string) error {
	fake.followers = append(fake.followers, user)
	return nil
}

func (fake *fakeIllustrator) Orders(user string) ([]pictures.Order, error) {
	return fake.orders[user], nil
}

func (fake *fakeIllustrator) Stats(costs bool) pictures.Stats { return fakeStats(costs) }

func fakeStats(costs bool) pictures.Stats {
	stats := pictures.Stats{Drawn: 4, Failed: 1, DrawnToday: 2, LeftToday: 18, PerDay: 20}
	if costs {
		stats.Costs = &pictures.Costs{Spent: 0.5, Since: "2026-12-30", Notes: []pictures.Note{}}
	}
	return stats
}

func (fake *fakeIllustrator) Reset() (int, error) {
	fake.resets++
	return 7, nil
}

func TestIllustration(test *testing.T) {
	index, err := loadHouses()
	if err != nil {
		test.Fatal(err)
	}
	fake := &fakeIllustrator{}
	handler := New(index, fake, nil, nil, "", nil)
	house := func(address string) (found houses.House) {
		response := request(handler, "GET", "/v1/house?address="+url.QueryEscape(address), "")
		if err := json.Unmarshal(response.Body.Bytes(), &found); err != nil {
			test.Fatal(err)
		}
		return found
	}

	if photographed := house("Невский 28"); photographed.Photo == nil || photographed.Illustration == "" {
		test.Errorf("a house with a photo can be drawn too: %+v", photographed)
	}
	target := house("проспект Медиков10 к2").Illustration
	if target == "" || fake.calls != 0 {
		test.Fatalf("address of the drawing %q, %d drawings", target, fake.calls)
	}
	var around struct {
		House  houses.House
		Nearby []houses.House
	}
	response := request(handler, "GET", "/v1/house/nearby?address="+url.QueryEscape("проспект Медиков10 к2"), "")
	if err := json.Unmarshal(response.Body.Bytes(), &around); err != nil {
		test.Fatal(err)
	}
	if around.House.Illustration != target || len(around.Nearby) == 0 {
		test.Errorf("unexpected answer %s", response.Body)
	}
	for _, near := range around.Nearby {
		if near.Illustration == "" {
			test.Errorf("%s cannot be drawn", near.Address)
		}
	}

	for status, code := range map[pictures.Status]int{
		pictures.Ready: 200, pictures.Drawing: 202, pictures.Unknown: 404, pictures.Limited: 429, pictures.Failed: 502,
		pictures.Absent: 204,
	} {
		fake.picture = pictures.Picture{Status: status, File: []byte("jpeg"), Stage: pictures.Studying}
		response := request(handler, "GET", target, "")
		if response.Code != code {
			test.Errorf("status %d: got %d, want %d", status, response.Code, code)
		}
		if code == 202 && strings.TrimSpace(response.Body.String()) != `{"stage":"studying","status":"drawing"}` {
			test.Errorf("unexpected answer %s", response.Body)
		}
	}

	if fake.started != 0 {
		test.Error("GET started a drawing")
	}
	fake.picture = pictures.Picture{Status: pictures.Absent}
	if response := paidIntentRequest(handler, "POST", target, "", explicitPaidIntent); response.Code != 202 || fake.started != 1 {
		test.Errorf("POST: got %d, %d started", response.Code, fake.started)
	}

	// A browser that has the drawing does not load it again.
	fake.picture = pictures.Picture{Status: pictures.Ready, File: []byte("jpeg")}
	tag := request(handler, "GET", target, "").Header().Get("ETag")
	again := httptest.NewRequest("GET", target, nil)
	again.Header.Set("If-None-Match", tag)
	unchanged := httptest.NewRecorder()
	handler.ServeHTTP(unchanged, again)
	if tag == "" || unchanged.Code != 304 {
		test.Errorf("tag %q, got %d", tag, unchanged.Code)
	}

	path, _, _ := strings.Cut(target, "?")
	if response := request(handler, "GET", path+"/story", ""); response.Code != 404 {
		test.Errorf("a story without a drawing: %d", response.Code)
	}
	fake.story = &pictures.Story{Prompt: "Башня", Unique: "Глобус", Photos: 2}
	checkJSON(test, request(handler, "GET", path+"/story", ""), 200, `{"prompt":"Башня","unique":"Глобус","photos":2}`)

	calls := fake.calls
	if response := request(handler, "GET", illustrationPath+"0000", ""); response.Code != 404 || fake.calls != calls {
		test.Errorf("an unknown house: %d", response.Code)
	}

	// Without a key the server neither offers drawings nor serves them.
	handler = New(index, nil, nil, nil, "", nil)
	if off := house("проспект Медиков10 к2"); off.Illustration != "" {
		test.Errorf("unexpected drawing %q", off.Illustration)
	}
	for _, address := range []string{target, path + "/story"} {
		if response := request(handler, "GET", address, ""); response.Code != 404 {
			test.Errorf("%s: got %d without a key", address, response.Code)
		}
	}
}

func TestResetIllustrations(test *testing.T) {
	wrongCodePause = 0
	const path = "/v1/illustrations/reset"
	fake := &fakeIllustrator{}
	handler := New(&houses.Index{}, fake, nil, nil, "секрет", nil)
	for body, code := range map[string]int{`{"code":"не тот"}`: 403, `{"code":""}`: 403, `{}`: 403, `code`: 400} {
		if response := request(handler, "POST", path, body); response.Code != code {
			test.Errorf("%s: got %d, want %d", body, response.Code, code)
		}
	}
	if response := request(New(&houses.Index{}, fake, nil, nil, "", nil), "POST", path, `{"code":""}`); response.Code != 404 {
		test.Errorf("got %d without a code of the owner", response.Code)
	}
	if fake.resets != 0 {
		test.Fatal("a reset without the code")
	}
	checkJSON(test, request(handler, "POST", path, `{"code":"секрет"}`), 200, `{"removed":7}`)
	if fake.resets != 1 {
		test.Errorf("%d resets", fake.resets)
	}
}
