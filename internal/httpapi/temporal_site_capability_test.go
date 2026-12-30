package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
)

func TestReviewedSiteResearchBlockGET(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	m, e := citymap.Load(dir, nil, t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	defer m.Close()
	if e = m.EnableOSMEnrichment(dir); e != nil {
		t.Fatal(e)
	}
	var calls atomic.Int32
	if e = m.EnableFullResearch(t.TempDir(), 2, 1, func(context.Context, citymap.ResearchRequest, func(string)) (citymap.ResearchResult, error) {
		calls.Add(1)
		return citymap.ResearchResult{}, nil
	}); e != nil {
		t.Fatal(e)
	}
	original := http.DefaultTransport
	http.DefaultTransport = provider{}
	t.Cleanup(func() { http.DefaultTransport = original })
	visitors, e := auth.New([]auth.Provider{auth.Yandex("id", "secret")}, "https://api.example"+CallbackPath, "https://app.example/", 2, "owner")
	if e != nil {
		t.Fatal(e)
	}
	handler := New(nil, nil, nil, nil, "", visitors, m)
	signIn := func(person string) string {
		sum := sha256.Sum256([]byte("verifier"))
		start := request(handler, "GET", "/v1/auth/start?provider=yandex&challenge="+base64.RawURLEncoding.EncodeToString(sum[:]), "")
		page, _ := url.Parse(start.Header().Get("Location"))
		back := request(handler, "GET", CallbackPath+"?code="+person+"&state="+url.QueryEscape(page.Query().Get("state")), "")
		page, _ = url.Parse(back.Header().Get("Location"))
		body, _ := json.Marshal(map[string]string{"ticket": page.Query().Get("signin"), "verifier": "verifier"})
		out := request(handler, "POST", "/v1/auth/session", string(body))
		var result struct{ Session string }
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &result) != nil || result.Session == "" {
			t.Fatal(out.Code, out.Body)
		}
		return result.Session
	}
	sessions := []string{"", signIn("not-owner"), signIn("owner")}
	for _, enabled := range []bool{false, true} {
		m.EnableManagedRetrieval(enabled)
		for _, feature := range []string{"samui-osm-way-291067428", "samui-osm-way-189845960", "samui-osm-way-201742910"} {
			for _, enrichment := range []string{"", "&enrichment=1"} {
				for _, session := range sessions {
					req := httptest.NewRequest("GET", "/v1/feature/"+feature+"?city=samui"+enrichment, nil)
					if session != "" {
						req.Header.Set("Authorization", "Bearer "+session)
					}
					out := httptest.NewRecorder()
					handler.ServeHTTP(out, req)
					var d citymap.Detail
					if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &d) != nil || d.ResearchBlockReason != "site_identity_label_unresolved" || d.ResearchRefreshAvailable == nil || *d.ResearchRefreshAvailable || d.ManagedRefreshAvailable || d.ManagedSiteAvailable || d.Reason == "site_identity_label_unresolved" || out.Header().Get("Cache-Control") != "no-store" {
						t.Fatal(enabled, feature, enrichment, out.Code, out.Body)
					}
					if fact, ok := d.BuildingFacts["name"]; ok && fact.Value != "" {
						t.Fatal("site became building name", fact)
					}
				}
			}
		}
	}
	for _, session := range sessions[1:] {
		req := httptest.NewRequest("GET", "/v1/research/quota", nil)
		req.Header.Set("Authorization", "Bearer "+session)
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != 200 {
			t.Fatal(out.Code, out.Body)
		}
	}
	if calls.Load() != 0 {
		t.Fatal("GET started work")
	}
	// Unrelated ONEP site keeps established behavior.
	out := request(handler, "GET", "/v1/feature/samui-osm-way-528654088?city=samui&enrichment=1", "")
	if out.Code != 200 || strings.Contains(out.Body.String(), "research_block_reason") {
		t.Fatal(out.Code, out.Body)
	}
}
