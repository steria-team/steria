package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

// loadHouses shares the dataset between the tests: reading it is most of their
// time, and the handlers only read the index.
var loadHouses = sync.OnceValues(houses.Load)

func request(handler http.Handler, method, target, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Origin", "https://steria-team.github.io")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, req)
	return response
}

func checkJSON(test *testing.T, response *httptest.ResponseRecorder, status int, expected string) {
	test.Helper()
	if response.Code != status || !strings.HasPrefix(response.Header().Get("Content-Type"), "application/json") {
		test.Fatalf("expected JSON with status %d, got %d: %s", status, response.Code, response.Body)
	}
	var got, want any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		test.Fatal(err)
	}
	if err := json.Unmarshal([]byte(expected), &want); err != nil {
		test.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		test.Errorf("got %s, want %s", response.Body, expected)
	}
}

// The new provenance projection is additive; assert legacy fields remain byte
// semantically equivalent while requiring the new facts block on modern GET.
func checkLegacyWithFacts(test *testing.T, response *httptest.ResponseRecorder, status int, expected string) {
	test.Helper()
	var body map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		test.Fatal(err)
	}
	var facts map[string]houses.BuildingFact
	if err := json.Unmarshal(body["building_facts"], &facts); err != nil || len(facts) == 0 {
		test.Fatal("missing canonical facts", err)
	}
	delete(body, "building_facts")
	stripped, _ := json.Marshal(body)
	response.Body.Reset()
	response.Body.Write(stripped)
	checkJSON(test, response, status, expected)
}
func TestHouse(test *testing.T) {
	index, err := loadHouses()
	if err != nil {
		test.Fatal(err)
	}
	handler := New(index, nil, nil, nil, "", nil)
	get := func(address string) *httptest.ResponseRecorder {
		return request(handler, "GET", "/v1/house?address="+url.QueryEscape(address), "")
	}
	checkLegacyWithFacts(test, get("проспект Медиков10 к2"), 200, `{
		"r_adress":"проспект Медиков10 к2","r_name":"","r_years_string":"2015",
		"r_architect":null,"r_style":null,"lat":59.974136,"lon":30.314848
	}`)
	checkLegacyWithFacts(test, get("Каменноостровский проспект, дом 59"), 200, `{
		"r_adress":"197022, г.Санкт-Петербург, Каменноостровский проспект, дом 59, литера А",
		"r_name":"Доходный дом И. Д. Агафонова","r_years_string":"1908-1909",
		"r_architect":"Мульханов П. М.","r_style":"Модерн","lat":59.972496,"lon":30.306528,
		"photo":{
			"url":"/v1/photo/efa30a00f833405a",
			"page":"https://commons.wikimedia.org/wiki/File:Kamennoostrovsky59.jpg",
			"author":"Potekhin","license":"CC BY-SA 3.0"
		},
		"purpose":{"was":"Доходный дом"}
	}`)
	checkJSON(test, request(handler, "GET", "/v1/house", ""), 400, `{
		"message":{"address":"Missing required parameter in the JSON body or the post body or the query string"}
	}`)

	const singer = "г.Санкт-Петербург, Невский проспект, дом 28, литера А"
	const manege = "191123, г.Санкт-Петербург, Манежный переулок, дом 15-17, литера А"
	const line = "199178, г.Санкт-Петербург, 10-я линия В.О., дом 23, литера А"
	const bolshoy = "г.Санкт-Петербург, Большой проспект П.С., дом 10, литера А"
	for query, want := range map[string]string{
		"Большая Монетная ул. 16к7-10,31 лит. И": "197061, г.Санкт-Петербург, Большая Монетная улица, дом 16, корпус 7-10,31, литера И",
		"пр. Чернышевского 16,14/59":             "191123, г.Санкт-Петербург, проспект Чернышевского, дом 16,14/59",
		"манежный пер 15-17":                     manege,
		"Манежный пеР 15-17":                     manege,
		"Невский 28":                             singer,
		"Невский пр., д. 28 лит. А":              singer,
		"Санкт-Петербург, Невский проспект, 28":  singer,

		"Невский проспект, 28, Санкт-Петербург":         singer,
		"Санкт-Петербург, 191186, Невский проспект, 28": singer,
		"Невский 28, 191186": singer,
		"Невский 28, г. Санкт-Петербург, Россия, 191186": singer,
		"Невский пр., д. 28, лит. А, СПб":                singer,

		"невский 28а":             singer,
		"10 линия 23":             line,
		"10 я линия 23":           line,
		"10-я линия в.о 23":       line,
		"Большой пр. П.С. 10":     bolshoy,
		"Большой проспект п.с 10": bolshoy,
		"парашютная 61к4":         "Парашютная улица61 к4",
	} {
		test.Run(query, func(test *testing.T) {
			test.Parallel()
			response := get(query)
			var house houses.House
			if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &house) != nil || house.Address != want {
				test.Fatalf("got %d: %s, want %q", response.Code, response.Body, want)
			}
			if response.Header().Get("X-Data-Attribution") == "" {
				test.Error("missing attribution")
			}
		})
	}

	for _, query := range []string{"bad", "Невский", "Невский 9999", "Большой проспект 10", "28", ""} {
		checkJSON(test, get(query), 500, `{"message":{"Error":"Could not get information at this address: `+query+`"}}`)
	}
}

func TestHouseMissLog(test *testing.T) {
	var output strings.Builder
	original := log.Writer()
	log.SetOutput(&output)
	test.Cleanup(func() { log.SetOutput(original) })

	address := "Невский 9999\n" + strings.Repeat("а", 300) + "end"
	request(New(&houses.Index{}, nil, nil, nil, "", nil), "GET", "/v1/house?address="+url.QueryEscape(address), "")
	line := output.String()
	if !strings.Contains(line, `address="Невский 9999\n`) || strings.Count(line, "\n") != 1 || strings.Contains(line, "end") {
		test.Errorf("unexpected log entry: %q", line)
	}
}

func TestRoutes(test *testing.T) {
	handler := New(&houses.Index{}, nil, nil, nil, "", nil)
	response := request(handler, "GET", "/test", "")
	if response.Code != 200 || response.Body.String() != "test" {
		test.Fatalf("unexpected probe response: %d %s", response.Code, response.Body)
	}
	for _, route := range []struct {
		method string
		path   string
		status int
	}{
		{"POST", "/unknown", 404},
		{"GET", "/debug-sentry", 404},
		{"GET", "/", 405},
		{"POST", "/v1/house", 405},
		{"GET", "/v1/house", 400},
		{"OPTIONS", "/v1/house", 204},
		{"GET", "/v1/house/nearby", 400},
		{"OPTIONS", "/v1/house/nearby", 204},
		{"GET", "/v1/architect", 400},
		{"OPTIONS", "/v1/architect", 204},
		{"GET", "/v1/suggest", 200},
		{"POST", "/v1/suggest", 405},
		{"OPTIONS", "/v1/suggest", 204},
		{"OPTIONS", "/", 204},
	} {
		response := request(handler, route.method, route.path, "")
		if response.Code != route.status || response.Header().Get("Access-Control-Allow-Origin") != "*" {
			test.Errorf("%s %s: status %d, headers %v", route.method, route.path, response.Code, response.Header())
		}
		if route.method == "OPTIONS" && response.Header().Get("Access-Control-Allow-Methods") == "" {
			test.Error("missing preflight methods")
		}
	}
}

func TestSuggest(test *testing.T) {
	response := request(New(&houses.Index{}, nil, nil, nil, "", nil), "GET", "/v1/suggest?q=x", "")
	checkJSON(test, response, 200, `{"suggestions":[]}`)
	if response.Header().Get("X-Data-Attribution") == "" || response.Header().Get("Cache-Control") == "" {
		test.Errorf("missing headers: %v", response.Header())
	}
}
