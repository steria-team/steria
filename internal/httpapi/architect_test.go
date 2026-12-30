package httpapi

import (
	"encoding/json"
	"net/url"
	"testing"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

func TestArchitect(test *testing.T) {
	index, err := loadHouses()
	if err != nil {
		test.Fatal(err)
	}
	fake := &drawer{now: pictures.Absent}
	handler := New(index, fake, nil, nil, "", nil)
	response := request(handler, "GET", "/v1/architect?name="+url.QueryEscape("Сюзор П. Ю."), "")
	var got struct{ Works []houses.House }
	if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &got) != nil {
		test.Fatalf("got %d: %s", response.Code, response.Body)
	}
	if len(got.Works) < 40 || got.Works[0].Illustration == "" || response.Header().Get("X-Data-Attribution") == "" {
		test.Errorf("unexpected answer: %s", response.Body)
	}
	if fake.started != 0 {
		test.Error("the list started a drawing")
	}
	for _, name := range []string{"Никто Н. Н.", "ТП", "не установлен"} {
		if response := request(handler, "GET", "/v1/architect?name="+url.QueryEscape(name), ""); response.Code != 404 {
			test.Errorf("%s: got %d, want 404", name, response.Code)
		}
	}
}
