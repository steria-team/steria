package pictures

import (
	"context"
	"strings"
	"testing"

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
	const found = "Вот ответ:\n```json\n" +
		`{"confidence":"high","floors":"6","details":["glass globe on a corner tower"]}` + "\n```\nГотово {}"
	page := []string{"https://example.org/singer"}
	for _, item := range []struct {
		name, answer string
		sources      []string
		want         Confidence
	}{
		{"found", found, page, High},
		{"no sources", found, nil, Medium},
		{"nothing found", `{"confidence":"none"}`, page, None},
		{"sure but empty", `{"confidence":"high","setting":"a street"}`, page, None},
	} {
		test.Run(item.name, func(test *testing.T) {
			fake := &fakeResearcher{answer: item.answer, sources: item.sources}
			facts, err := Look(context.Background(), fake, Cities["spb"], singer(), true)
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
		})
	}
}

func TestLookRejectsBadAnswers(test *testing.T) {
	for _, answer := range []string{"", "ничего не нашёл", `{"confidence":"high"`, `{"confidence":"sure","floors":"6"}`} {
		if _, err := Look(context.Background(), &fakeResearcher{answer: answer}, Cities["spb"], singer(), true); err == nil {
			test.Errorf("no error for %q", answer)
		}
	}
}

func TestPrompt(test *testing.T) {
	city := Cities["spb"]
	drawn := Prompt(city, Facts{
		Confidence: High, Subject: "an Art Nouveau office building", Floors: "6",
		Details: []string{"glass globe", "bronze eagles"},
	})
	for _, part := range []string{"Art Nouveau office", "Floors: 6", "glass globe; bronze eagles", city.Look, Frame} {
		if !strings.Contains(drawn, part) {
			test.Errorf("the prompt lacks %q", part)
		}
	}
	if strings.Contains(drawn, "Roof:") {
		test.Error("the prompt has an empty fact")
	}

	neutral := Prompt(city, Facts{Confidence: None, Subject: "an office"})
	if strings.Contains(neutral, "office") || !strings.Contains(neutral, city.Neutral) {
		test.Errorf("a building without facts must get the neutral scene, got %s", neutral)
	}
}
