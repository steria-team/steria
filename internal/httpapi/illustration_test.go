package httpapi

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type fakeIllustrator struct {
	status pictures.Status
	calls  int
}

func (fake *fakeIllustrator) Get(houses.House) ([]byte, pictures.Status, error) {
	fake.calls++
	return []byte("jpeg"), fake.status, nil
}

func TestIllustration(test *testing.T) {
	index, err := houses.Load()
	if err != nil {
		test.Fatal(err)
	}
	fake := &fakeIllustrator{}
	handler := New(index, fake)
	house := func(address string) (found houses.House) {
		response := request(handler, "GET", "/v1/house?address="+url.QueryEscape(address), "")
		if err := json.Unmarshal(response.Body.Bytes(), &found); err != nil {
			test.Fatal(err)
		}
		return found
	}

	if photographed := house("Невский 28"); photographed.Photo == nil || photographed.Illustration != "" {
		test.Errorf("a house with a photo needs no drawing: %+v", photographed)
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
		if (near.Photo == nil) != (near.Illustration != "") {
			test.Errorf("%s: photo %v, drawing %q", near.Address, near.Photo, near.Illustration)
		}
	}

	for status, code := range map[pictures.Status]int{
		pictures.Ready: 200, pictures.Drawing: 202, pictures.Unknown: 404, pictures.Limited: 429, pictures.Failed: 502,
	} {
		fake.status = status
		response := request(handler, "GET", target, "")
		if response.Code != code {
			test.Errorf("status %d: got %d, want %d", status, response.Code, code)
		}
		if cached := response.Header().Get("Cache-Control") != "no-store"; cached != (code == 200) {
			test.Errorf("%d: Cache-Control %q", code, response.Header().Get("Cache-Control"))
		}
	}

	calls := fake.calls
	if response := request(handler, "GET", illustrationPath+"0000", ""); response.Code != 404 || fake.calls != calls {
		test.Errorf("an unknown house: %d", response.Code)
	}

	// Without a key the server neither offers drawings nor serves them.
	handler = New(index, nil)
	if off := house("проспект Медиков10 к2"); off.Illustration != "" {
		test.Errorf("unexpected drawing %q", off.Illustration)
	}
	if response := request(handler, "GET", target, ""); response.Code != 404 {
		test.Errorf("got %d without a key", response.Code)
	}
}
