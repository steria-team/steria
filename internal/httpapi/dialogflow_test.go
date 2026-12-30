package httpapi

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestDialogflow(test *testing.T) {
	handler := New(&houses.Index{}, nil, nil, nil, "", nil)
	post := func(body string) *httptest.ResponseRecorder {
		return request(handler, "POST", "/", body)
	}
	checkJSON(test, post(`{"queryResult":{"intent":{"displayName":"Version"}}}`), 200,
		`{"fulfillmentMessages":[{"text":{"text":["`+Version+`"]}}]}`)
	checkJSON(test, post(`{"queryResult":{"intent":{"displayName":"Other"}}}`), 200,
		`{"fulfillmentMessages":[{"text":{"text":["testing 4.0"]}}]}`)
	checkJSON(test, post(`{"queryResult":{"intent":{"displayName":"ErrorHelp"},
		"fulfillmentMessages":[{"text":{"text":["Подсказка"]}}]}}`), 200, `{
			"fulfillmentMessages":[{"text":{"text":["Подсказка"]}}],
			"followupEventInput":{"name":"event_error","languageCode":"en-US",
			"parameters":{"error_type":"TestError","error_text":""}}
		}`)
	checkJSON(test, post(`{"session":"sessions/123"}`), 200, `{
		"followupEventInput":{"name":"event_error","languageCode":"en-US",
			"parameters":{"error_type":"InvalidRequest","error_text":"Missing queryResult.intent"}},
		"outputContexts":[{"name":"sessions/123/contexts/ErrorData","lifespanCount":5,
			"parameters":{"error_type":"InvalidRequest","error_text":"Missing queryResult.intent"}}]
	}`)
	for _, invalid := range []string{"", "{", "{}{}", "null", "{}"} {
		if response := post(invalid); response.Code != 400 {
			test.Errorf("got %d for %q, want 400", response.Code, invalid)
		}
	}
	if response := post(strings.Repeat(" ", 1<<20+1)); response.Code != 413 {
		test.Errorf("got %d for oversized request, want 413", response.Code)
	}
}
