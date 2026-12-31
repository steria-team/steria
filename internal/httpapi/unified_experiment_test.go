package httpapi

import (
	"context"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestOwnerTextExperimentAuthDefaultDisabled(t *testing.T) {
	m, e := citymap.Load("", nil)
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	var calls atomic.Int32
	if e = m.EnableUnifiedResearch(t.TempDir(), 10, 100, 600000, true, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		calls.Add(1)
		return citymap.ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	t.Setenv("MAP_OWNER_TEXT_EXPERIMENT_ENABLED", "false")
	v, e := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	owner, visitor := visitorSession(t, v, "owner"), visitorSession(t, v, "visitor")
	app := New(nil, nil, nil, nil, "", v, m)
	root := "/v1/admin/building-research/experiment"
	session := "/0123456789abcdef0123456789abcdef"
	for _, tc := range []struct {
		method, path, token, intent, body string
		code                              int
	}{
		{"GET", root, "", "", "", 403}, {"GET", root, visitor, "", "", 403}, {"GET", root, owner, "", "", 200},
		{"POST", root + "/begin", visitor, "explicit-experiment", `{"budget_milli_rub":30000,"confirm":true}`, 403},
		{"POST", root + "/begin", owner, "", `{"budget_milli_rub":30000,"confirm":true}`, 428},
		{"POST", root + "/begin", owner, "explicit-experiment", `{"budget_milli_rub":30000,"confirm":true}`, 503},
		{"POST", root + session + "/search", visitor, "explicit-search", `{"building_id":"msk-osm-way-1","confirm":true}`, 403},
		{"POST", root + session + "/review", visitor, "explicit-review", `{"job_id":"a","decision":"confirmed","confirm":true}`, 403},
		{"POST", root + session + "/stop", visitor, "explicit-experiment", `{"confirm":true}`, 403},
	} {
		r := httptest.NewRequest(tc.method, tc.path, strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		r.Header.Set("X-Steria-Intent", tc.intent)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != tc.code {
			t.Fatal(tc.method, tc.path, w.Code, w.Body)
		}
		if tc.method == "GET" && tc.token == owner && !strings.Contains(w.Body.String(), `"enabled":false`) {
			t.Fatal(w.Body)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("unexpected paid call")
	}
	for _, header := range []string{owner, "Basic " + owner, "Bearer  " + owner} {
		r := httptest.NewRequest("GET", root, nil)
		r.Header.Set("Authorization", header)
		w := httptest.NewRecorder()
		app.ServeHTTP(w, r)
		if w.Code != 403 {
			t.Fatal(w.Code, w.Body)
		}
	}

}
