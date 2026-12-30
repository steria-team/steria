package httpapi

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type fakePurposes struct {
	status  pictures.Status
	started int
}

func (fake *fakePurposes) Look(house houses.House) (*houses.Purpose, pictures.Status) {
	if fake.status == pictures.Ready {
		return &houses.Purpose{Now: "Склад", AI: true, Sources: []string{"https://a.example/"}}, fake.status
	}
	return house.KnownPurpose(), fake.status
}

func (fake *fakePurposes) Start(house houses.House, _ bool) (*houses.Purpose, pictures.Status, error) {
	fake.started++
	return house.KnownPurpose(), pictures.Drawing, nil
}

func TestPurpose(test *testing.T) {
	index, err := loadHouses()
	if err != nil {
		test.Fatal(err)
	}
	const address = "Каменноостровский проспект, дом 59"
	house, _ := index.Find(address)
	path := purposePath + house.ID()
	card := func(handler http.Handler) string {
		return request(handler, "GET", "/v1/house?address="+url.QueryEscape(address), "").Body.String()
	}

	bare := New(index, nil, nil, nil, "", nil)
	if answer := card(bare); !strings.Contains(answer, `"purpose":{"was":"Доходный дом"}`) || strings.Contains(answer, "purpose_url") {
		test.Errorf("without an AI: %s", answer)
	}
	if response := request(bare, "POST", path, ""); response.Code != 404 {
		test.Errorf("without an AI: got %d", response.Code)
	}

	fake := &fakePurposes{status: pictures.Absent}
	handler := New(index, nil, nil, fake, "", nil)
	if answer := card(handler); !strings.Contains(answer, `"purpose_url":"`+path+`"`) {
		test.Errorf("no way to ask: %s", answer)
	}
	for status, code := range map[pictures.Status]int{
		pictures.Drawing: 202, pictures.Absent: 204, pictures.Unknown: 404, pictures.Limited: 429, pictures.Failed: 502,
	} {
		fake.status = status
		if response := request(handler, "GET", path, ""); response.Code != code {
			test.Errorf("status %d: got %d, want %d", status, response.Code, code)
		}
	}
	fake.status = pictures.Ready
	checkLegacyWithFacts(test, request(handler, "GET", path, ""), 200, `{"now":"Склад","ai":true,"sources":["https://a.example/"]}`)
	if answer := card(handler); !strings.Contains(answer, `"now":"Склад"`) || strings.Contains(answer, "purpose_url") {
		test.Errorf("with an answer: %s", answer)
	}
	if fake.started != 0 {
		test.Errorf("%d searches started by GET", fake.started)
	}

	fake.status = pictures.Absent
	if response := paidIntentRequest(handler, "POST", path, "", explicitPaidIntent); response.Code != 202 || fake.started != 1 {
		test.Errorf("got %d, %d started", response.Code, fake.started)
	}
	visitors, err := auth.New([]auth.Provider{auth.Yandex("id", "secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if err != nil {
		test.Fatal(err)
	}
	guarded := New(index, nil, nil, fake, "", visitors)
	forged := httptest.NewRequest("POST", path, nil)
	forged.Header.Set("Authorization", "Bearer forged")
	response := httptest.NewRecorder()
	guarded.ServeHTTP(response, forged)
	if response.Code != 401 || fake.started != 1 {
		test.Errorf("without a session: got %d, %d started", response.Code, fake.started)
	}
	fake.status = pictures.Ready
	if response := request(guarded, "POST", path, ""); response.Code != 200 {
		test.Errorf("what is known needs no session: got %d", response.Code)
	}
}
