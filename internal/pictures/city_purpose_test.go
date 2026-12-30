package pictures

import (
	"context"
	"encoding/json"
	"github.com/steria-team/steria/internal/citymap"
	"os"
	"testing"
)

func TestCityPurposeExactEvidenceNoSiteOrTemporalGuess(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Name: "Example Building", Address: "10 Example Street", Scope: "building"}
	url := "https://en.wikipedia.org/wiki/Example_Building"
	tests := []struct {
		field, value, excerpt string
		want                  bool
	}{
		{"purpose", "museum", "Example Building at 10 Example Street in Moscow now houses a museum.", true},
		{"original_purpose", "post office", "Example Building at 10 Example Street in Moscow was built as a post office.", true},
		{"purpose", "museum", "Example Building at 10 Example Street in Moscow was built as a museum.", false},
		{"original_purpose", "museum", "Example Building at 10 Example Street in Moscow now houses a museum.", false},
		{"purpose", "museum", "Example Building at 11 Example Street in Moscow now houses a museum.", false},
		{"purpose", "museum", "Example Building at 10 Example Street in Bangkok now houses a museum.", false},
		{"purpose", "museum", "Example Building at 10 Example Street in Moscow. Other Building now houses a museum.", false},
		{"purpose", "museum", "Example Building at 10 Example Street in Moscow nearby pavilion now houses a museum.", false},
		{"purpose", "museum", "Other Building at 10 Example Street in Moscow now houses a museum.", false},
	}
	for _, tc := range tests {
		t.Run(tc.excerpt+tc.field, func(t *testing.T) {
			raw, _ := json.Marshal(map[string]any{"facts": []proposedFact{{Field: tc.field, Value: tc.value, URL: url, Excerpt: tc.excerpt}}})
			facts, err := verifyCityPurpose(context.Background(), req, string(raw), []string{url}, func(context.Context, string) (string, error) { return tc.excerpt, nil })
			if err != nil || (len(facts) > 0) != tc.want {
				t.Fatal(facts, err)
			}
		})
	}
}
func TestCityPurposeSourcePolicyAndRussianRobots(t *testing.T) {
	for _, raw := range []string{"https://ru.wikipedia.org/wiki/Манеж", "https://ru.wikipedia.org/wiki/Москва"} {
		if _, ok := safeRetrievalURL(raw); !ok {
			t.Fatal(raw)
		}
	}
	for _, raw := range []string{"https://ru.wikipedia.org/wiki/Служебная:Поиск", "https://ru.wikipedia.org/wiki/Special:Search", "https://ru.wikipedia.org/w/index.php", "https://ru.wikipedia.org/wiki/Москва?foo=1"} {
		if _, ok := safeRetrievalURL(raw); ok {
			t.Fatal(raw)
		}
	}
	if p := os.Getenv("PURPOSE_RU_ROBOTS_FIXTURE"); p != "" {
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		u, _ := safeRetrievalURL("https://ru.wikipedia.org/wiki/Манеж")
		if !robotsAllows(string(raw), u.EscapedPath()) || robotsAllows(string(raw), "/w/index.php") {
			t.Fatal("actual RU robots rules")
		}
	}
}
