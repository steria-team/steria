package httpapi

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/pictures"
)

func TestAIExpensesOwnerReadOnly(t *testing.T) {
	dir := t.TempDir()
	l, err := pictures.OpenAIExpenseLedger(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	y := pictures.NewYandex("fixture", "fixture")
	y.RequireAIExpenseLedger(l)
	s, err := pictures.NewService(dir, pictures.Cities["spb"], y, 20)
	if err != nil {
		t.Fatal(err)
	}
	visitors, err := auth.New([]auth.Provider{auth.Yandex("fixture", "fixture-secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if err != nil {
		t.Fatal(err)
	}
	owner, visitor := visitorSession(t, visitors, "owner"), visitorSession(t, visitors, "visitor")
	app := New(nil, s, nil, nil, "", visitors)
	const path = "/v1/admin/ai-expenses"
	for _, token := range []string{"", visitor} {
		r := paidIntentRequest(app, "GET", path, token, "")
		if r.Code != 403 || r.Header().Get("Cache-Control") != "no-store" {
			t.Fatal(r.Code, r.Body)
		}
	}
	r := paidIntentRequest(app, "GET", path+"?day=all&offset=0&limit=20", owner, "")
	if r.Code != 200 || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal(r.Code, r.Body)
	}
	var summary pictures.AIExpenseSummary
	if json.Unmarshal(r.Body.Bytes(), &summary) != nil || summary.Day != "all" || summary.HistoricalComplete || summary.ActualMilliRub != nil || summary.CallCount != 0 || summary.CoverageStartedAt.IsZero() || summary.Calls == nil || summary.ByOperation == nil {
		t.Fatal(r.Body)
	}
	if !strings.Contains(r.Body.String(), "\"actual_milli_rub\":null") || !strings.Contains(r.Body.String(), "\"next_offset\":null") {
		t.Fatal(r.Body)
	}
	for _, q := range []string{"day=bad", "offset=-1", "limit=201", "offset=999999"} {
		if r := paidIntentRequest(app, "GET", path+"?"+q, owner, ""); r.Code != 400 {
			t.Fatal(r.Code, r.Body)
		}
	}
	if r := paidIntentRequest(app, "POST", path, owner, ""); r.Code != 405 {
		t.Fatal(r.Code, r.Body)
	}
	l.Close()
	if r := paidIntentRequest(app, "GET", path, owner, ""); r.Code != 503 {
		t.Fatal(r.Code, r.Body)
	}
}
