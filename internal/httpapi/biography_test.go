package httpapi

import (
	"net/url"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

type fakeBiographer struct {
	now     pictures.Status
	started int
}

func (fake *fakeBiographer) Look(string, []houses.House) (*pictures.Biography, pictures.Status, error) {
	return &pictures.Biography{FullName: "Имя", Text: "Текст", Sources: []string{"https://a.example/"}}, fake.now, nil
}

func (fake *fakeBiographer) Start(_ string, works []houses.House, _ bool) (*pictures.Biography, pictures.Status, error) {
	if len(works) > 0 {
		fake.started++
	}
	return nil, pictures.Drawing, nil
}

func TestBiography(test *testing.T) {
	index, err := houses.Load()
	if err != nil {
		test.Fatal(err)
	}
	fake := &fakeBiographer{now: pictures.Ready}
	target := "/v1/architect/biography?name=" + url.QueryEscape("Сюзор П. Ю.")
	open := New(index, nil, fake, nil, "", nil)
	checkJSON(test, request(open, "GET", target, ""), 200, `{"full_name":"Имя","text":"Текст","sources":["https://a.example/"]}`)
	for status, code := range map[pictures.Status]int{
		pictures.Absent: 204, pictures.Drawing: 202, pictures.Unknown: 404, pictures.Limited: 429, pictures.Failed: 502,
	} {
		fake.now = status
		if response := request(open, "GET", target, ""); response.Code != code || fake.started != 0 {
			test.Errorf("status %d: got %d, %d started", status, response.Code, fake.started)
		}
	}
	fake.now = pictures.Absent
	visitors, err := auth.New([]auth.Provider{auth.Yandex("id", "secret")},
		"https://api.example"+CallbackPath, "https://app.example/", 2, "")
	if err != nil {
		test.Fatal(err)
	}
	if response := request(New(index, nil, fake, nil, "", visitors), "POST", target, ""); response.Code != 401 || fake.started != 0 {
		test.Errorf("without a sign-in: got %d, %d started", response.Code, fake.started)
	}
	if response := paidIntentRequest(open, "POST", target, "", explicitPaidIntent); response.Code != 202 || fake.started != 1 {
		test.Errorf("got %d, %d started", response.Code, fake.started)
	}
	other := "/v1/architect/biography?name=" + url.QueryEscape("Никто Н. Н.")
	for path, code := range map[string]int{other: 404, "/v1/architect/biography": 400} {
		if response := request(open, "POST", path, ""); response.Code != code || fake.started != 1 {
			test.Errorf("%s: got %d", path, response.Code)
		}
	}
	if response := request(open, "OPTIONS", target, ""); !strings.Contains(response.Header().Get("Access-Control-Allow-Methods"), "POST") {
		test.Error("browsers cannot ask for a biography")
	}
	if response := request(New(index, nil, nil, nil, "", nil), "GET", target, ""); response.Code != 404 {
		test.Errorf("without a biographer: got %d", response.Code)
	}
}

func TestBiographyWithOneWork(test *testing.T) {
	index, err := houses.Load()
	if err != nil {
		test.Fatal(err)
	}
	const name = "Корнфельд Я. А."
	if count := len(index.Works(name)); count != 1 {
		test.Fatalf("fixture must have exactly one work: got %d", count)
	}
	fake := &fakeBiographer{now: pictures.Absent}
	target := "/v1/architect/biography?name=" + url.QueryEscape(name)
	open := New(index, nil, fake, nil, "", nil)
	if response := request(open, "GET", target, ""); response.Code != 204 || fake.started != 0 {
		test.Fatalf("GET: got %d, %d started", response.Code, fake.started)
	}
	if response := paidIntentRequest(open, "POST", target, "", explicitPaidIntent); response.Code != 202 || fake.started != 1 {
		test.Fatalf("POST: got %d, %d started", response.Code, fake.started)
	}
	fake.now = pictures.Ready
	checkJSON(test, request(open, "GET", target, ""), 200, `{"full_name":"Имя","text":"Текст","sources":["https://a.example/"]}`)
}
