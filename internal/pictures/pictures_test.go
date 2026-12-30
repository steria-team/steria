package pictures

import (
	"context"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/steria-team/steria/internal/houses"
)

type fakeResearcher struct {
	answer  string
	sources []string
	prompt  string
}

func (fake *fakeResearcher) Research(_ context.Context, prompt string, _ bool) (string, []string, error) {
	fake.prompt = prompt
	return fake.answer, fake.sources, nil
}

func singer() houses.House {
	style, lat, lon := "Модерн", 59.935859, 30.32587
	return houses.House{Address: "Невский проспект, дом 28", Name: "Дом Зингера", Style: &style, Lat: &lat, Lon: &lon}
}

func TestLook(test *testing.T) {
	const found = "Вот ответ:\n```json\n" + `{"confidence":"high","scene":"Шесть этажей,\n башня с глобусом"}` + "\n```\nГотово {}"
	page := []string{"https://example.org/singer"}
	for _, item := range []struct {
		name, answer string
		sources      []string
		search       bool
		want         Confidence
	}{
		{"found", found, page, true, High},
		{"cites nothing", found, nil, true, Medium},
		{"no search", found, nil, false, High},
		{"nothing found", `{"confidence":"none"}`, page, true, None},
		{"sure but empty", `{"confidence":"high","scene":" "}`, page, true, None},
	} {
		test.Run(item.name, func(test *testing.T) {
			fake := &fakeResearcher{answer: item.answer, sources: item.sources}
			facts, err := Look(context.Background(), fake, Cities["spb"], singer(), item.search)
			if err != nil {
				test.Fatal(err)
			}
			if facts.Confidence != item.want {
				test.Errorf("confidence %q, want %q", facts.Confidence, item.want)
			}
			for _, part := range []string{"Санкт-Петербург", "Невский проспект, дом 28", "Модерн", "59.935859"} {
				if !strings.Contains(fake.prompt, part) {
					test.Errorf("the question lacks %q", part)
				}
			}
			if strings.Contains(fake.prompt, "Архитектор:") {
				test.Error("the question names an unknown architect")
			}
			if strings.Contains(fake.prompt, "в интернете") != item.search {
				test.Error("the question must ask for a search only when there is one")
			}
		})
	}
}

func TestLookRejectsBadAnswers(test *testing.T) {
	for _, answer := range []string{"", "ничего не нашёл", `{"confidence":"high"`, `{"confidence":"sure","scene":"дом"}`} {
		if _, err := Look(context.Background(), &fakeResearcher{answer: answer}, Cities["spb"], singer(), true); err == nil {
			test.Errorf("no error for %q", answer)
		}
	}
}

func TestPrompt(test *testing.T) {
	for name, city := range Cities {
		scene := "Шесть этажей, угловая башня с глобусом."
		if prompt := Prompt(city, Facts{Confidence: High, Scene: scene}); !strings.HasSuffix(prompt, scene) || !strings.HasPrefix(prompt, city.Look) {
			test.Errorf("%s: unexpected prompt %s", name, prompt)
		}

		// A description of the length that is asked for must fit whole.
		full := strings.Repeat("я", maxScene)
		if prompt := Prompt(city, Facts{Confidence: High, Scene: full}); !strings.HasSuffix(prompt, full) {
			test.Errorf("%s: no room for %d characters", name, maxScene)
		}
		long := Prompt(city, Facts{Confidence: High, Scene: strings.Repeat("окна, ", 200)})
		if count := utf8.RuneCountInString(long); count > maxPrompt || !strings.HasSuffix(long, "окна") {
			test.Errorf("%s: %d characters: %s", name, count, long)
		}

		neutral := Prompt(city, Facts{Confidence: None, Scene: scene})
		if strings.Contains(neutral, scene) || !strings.Contains(neutral, city.Neutral) || utf8.RuneCountInString(neutral) > maxPrompt {
			test.Errorf("%s: unexpected neutral prompt %s", name, neutral)
		}
	}
}
