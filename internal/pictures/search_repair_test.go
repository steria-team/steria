package pictures

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

// Every way in which a model wraps the same answer must be read the same.
func TestPurposeAnswerForms(t *testing.T) {
	const page = "Example Building at 10 Example Street in Moscow was built as a post office."
	const source = "https://en.wikipedia.org/wiki/Example_Building"
	fact := `{"field":"original_purpose","value":"post office","url":"` + source + `","excerpt":"` + page + `"}`
	req := citymap.ResearchRequest{City: "msk", Name: "Example Building", Address: "10 Example Street", Scope: "building"}
	for _, tc := range []struct {
		name, answer string
		facts        int
		fails        bool
	}{
		{"plain", `{"facts":[` + fact + `]}`, 1, false},
		{"fenced", "```json\n{\"facts\":[" + fact + "]}\n```", 1, false},
		{"with an introduction", `Вот ответ [1]: {"facts":[` + fact + `]}`, 1, false},
		{"after thinking", `<think>[]</think>{"facts":[` + fact + `]}`, 1, false},
		{"bare list", `[` + fact + `]`, 1, false},
		{"nothing found", `{"facts":[]}`, 0, false},
		{"nothing found, bare list", `[]`, 0, false},
		{"nothing found, fenced list", "```json\n[]\n```", 0, false},
		{"not an answer", `Не знаю`, 0, true},
		{"cut off", `{"facts":[{"field":"purp`, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			facts, err := verifyCityPurpose(context.Background(), req, tc.answer, []string{source}, func(context.Context, string) (string, error) { return page, nil })
			if len(facts) != tc.facts || (err != nil) != tc.fails {
				t.Fatal(facts, err)
			}
		})
	}
}

// commonsWithoutSearch answers everything but the text search.
func commonsWithoutSearch(pages func(url.Values) []commonsPage, queries *[]url.Values) *http.Client {
	return &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		query := r.URL.Query()
		*queries = append(*queries, query)
		var body []byte
		if query.Get("generator") == "search" {
			body = []byte(`{"error":{"code":"cirrussearch-too-busy-error","info":"private text"}}`)
		} else {
			body, _ = json.Marshal(map[string]any{"batchcomplete": true, "query": map[string]any{"pages": append([]commonsPage{}, pages(query)...)}})
		}
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader(string(body))), Request: r}, nil
	})}
}

func TestCommonsSearchOutageLooksAroundInstead(t *testing.T) {
	req := citymap.ResearchRequest{City: "bangkok", Scope: "building", Name: "Example Hotel", Address: "25 Shore Road", Lat: 9.5, Lon: 100, PhotoOrigin: "automatic",
		RetrievalIdentity: &citymap.RetrievalIdentity{Scope: "building", Aliases: []string{"Example Inn"}}}
	good := managedCandidate("Example Hotel facade", "Example Hotel 25 Shore Road exterior")
	var crowd []commonsPage
	for i := range 20 {
		crowd = append(crowd, managedCandidate("Other house "+strings.Repeat("x", i+1), "Other house"))
	}
	for _, found := range []bool{true, false} {
		gate := citymap.OpenCommonsCircuit(t.TempDir(), nil)
		req.CommonsGate = gate
		ctx, scope := withCommonsGate(context.Background(), req)
		var queries []url.Values
		client := commonsWithoutSearch(func(query url.Values) []commonsPage {
			if query.Get("ggslimit") != commonsWideLimit {
				return crowd[:8]
			}
			if found {
				return append(append([]commonsPage{}, crowd...), good)
			}
			return crowd
		}, &queries)
		photo, err := findCommonsBuildingPhoto(ctx, req, client)
		if len(queries) != 3 || queries[1].Get("generator") != "search" || queries[2].Get("generator") != "geosearch" || queries[2].Get("ggslimit") != "50" || queries[2].Get("ggsradius") != "100" {
			t.Fatal(queries)
		}
		if found && (err != nil || photo == nil || photo.Page != good.ImageInfo[0].DescriptionURL) {
			t.Fatal(photo, err)
		}
		if !found {
			// A failure, not «there is no photo», and with its cause.
			failure := citymap.PhotoFailureFor(err)
			if photo != nil || failure.Code != "commons_api_error" || failure.APICode != "cirrussearch-too-busy-error" || failure.Operation != "named_search" {
				t.Fatal(photo, failure)
			}
		}
		// Other buildings go on, the automatic search included.
		if paused := gate.Availability(false); paused.Code != "" || scope.last.APICode != "cirrussearch-too-busy-error" {
			t.Fatal(paused, scope.last)
		}
	}
}

func TestCommonsSearchOutageNeverStartsPaidSearch(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Name: "Example Hotel", Address: "улица Каховка, 14 к1", Lat: 9.5, Lon: 100, AllowYandexPhotoDiscovery: true}
	var queries []url.Values
	client := commonsWithoutSearch(func(url.Values) []commonsPage { return nil }, &queries)
	photo, err := findCommonsBuildingPhoto(context.Background(), req, client, func(context.Context, string) ([]WebPhoto, error) {
		t.Fatal("paid search")
		return nil, nil
	})
	if photo != nil || err == nil || len(queries) != 2 {
		t.Fatal(photo, err, queries)
	}
}

// Commons that asks to wait is obeyed: no more requests, for anyone.
func TestCommonsSearchRetryAfterStillPauses(t *testing.T) {
	req := citymap.ResearchRequest{City: "bangkok", Scope: "building", Name: "Example Hotel", Address: "25 Shore Road", Lat: 9.5, Lon: 100, PhotoOrigin: "manual"}
	gate := citymap.OpenCommonsCircuit(t.TempDir(), nil)
	req.CommonsGate = gate
	ctx, _ := withCommonsGate(context.Background(), req)
	calls := 0
	client := &http.Client{Transport: commonsTransport(func(r *http.Request) (*http.Response, error) {
		calls++
		body, header := `{"batchcomplete":true}`, http.Header{}
		if r.URL.Query().Get("generator") == "search" {
			body, header = `{"error":{"code":"cirrussearch-too-busy-error"}}`, http.Header{"Retry-After": {"120"}}
		}
		return &http.Response{StatusCode: 200, Header: header, Body: io.NopCloser(strings.NewReader(body)), Request: r}, nil
	})}
	_, err := findCommonsBuildingPhoto(ctx, req, client)
	if err == nil || calls != 2 || gate.Availability(true).RetryAt.Before(time.Now().Add(100*time.Second)) {
		t.Fatal(err, calls, gate.Availability(true))
	}
}
