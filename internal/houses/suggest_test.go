package houses

import (
	"slices"
	"strings"
	"testing"
)

func TestSuggest(test *testing.T) {
	index, err := loadOnce()
	if err != nil {
		test.Fatal(err)
	}
	for query, want := range map[string]Suggestion{
		"н":                    {"street", "Невский проспект", "", "Невский проспект, "},
		"НЕВ":                  {"street", "Невский проспект", "", "Невский проспект, "},
		"Санкт-Петербург, Нев": {"street", "Невский проспект", "", "Невский проспект, "},
		"ул рубинш":            {"street", "улица Рубинштейна", "", "улица Рубинштейна, "},
		"бол мон":              {"street", "Большая Монетная улица", "", "Большая Монетная улица, "},
		"10-я линия в":         {"street", "10-я линия В.О.", "", "10-я линия В.О., "},
		"4 я сов":              {"street", "4-я Советская улица", "", "4-я Советская улица, "},
		"невский 28":           {"house", "Невский проспект, 28", `Дом компании "Зингер" - Дом книги`, "г.Санкт-Петербург, Невский проспект, дом 28, литера А"},
		"невский 28 лите":      {"house", "Невский проспект, 28", `Дом компании "Зингер" - Дом книги`, "г.Санкт-Петербург, Невский проспект, дом 28, литера А"},
		"Невский 28а":          {"house", "Невский проспект, 28 лит. А", `Дом компании "Зингер" - Дом книги`, "г.Санкт-Петербург, Невский проспект, дом 28, литера А"},
		"10 линия 23":          {"house", "10-я линия В.О., 23", "Доходный дом И. Д. Агафонова", "199178, г.Санкт-Петербург, 10-я линия В.О., дом 23, литера А"},
		"парашютная 61к":       {"house", "Парашютная улица, 61 к1", "", "Парашютная улица61 к1"},
		"кунсткам":             {"house", "Кунсткамера - Музей антропологии и этнографии им. Петра Великого", "Университетская набережная, 3", "г.Санкт-Петербург, Университетская набережная, дом 3, литера Б"},
		"рощинское шоссе, 6":   {"house", "Рощинское шоссе, 6", "посёлок Серово · нежилое", "Санкт-Петербург, посёлок Серово, Рощинское шоссе, дом 6, литера А"},
	} {
		test.Run(query, func(test *testing.T) {
			found := index.Suggest(query)
			if len(found) == 0 || found[0] != want {
				test.Errorf("got %q, want first %q", found, want)
			}
		})
	}

	for _, query := range []string{"", " ", ",", "zzz", "Невский 9999", strings.Repeat("невский ", 20)} {
		if found := index.Suggest(query); found == nil || len(found) != 0 {
			test.Errorf("%q: got %q, want an empty list", query, found)
		}
	}
}

// Every beginning of an address gives a list, and every item of it can be used.
func TestSuggestionsLead(test *testing.T) {
	index, err := loadOnce()
	if err != nil {
		test.Fatal(err)
	}
	for _, text := range []string{"Невский проспект, 28", "10-я линия В.О., 23", "набережная реки Мойки, 12", "Садовая 5 к1 лит. Б", "Эрмитаж"} {
		letters := []rune(text)
		for end := 1; end <= len(letters); end++ {
			query := string(letters[:end])
			found := index.Suggest(query)
			if len(found) > maxSuggestions {
				test.Errorf("%q: %d suggestions", query, len(found))
			}
			for _, item := range found {
				switch item.Type {
				case "house":
					if house, ok := index.Find(item.Query); !ok || house.Address != item.Query {
						test.Errorf("%q: %q opens %q", query, item.Query, house.Address)
					}
				case "street":
					next := index.Suggest(item.Query)
					if len(next) == 0 || slices.ContainsFunc(next, func(house Suggestion) bool { return house.Type != "house" }) {
						test.Errorf("%q: after %q got %q, want houses", query, item.Query, next)
					}
				}
			}
		}
	}
}

func BenchmarkSuggest(bench *testing.B) {
	index, err := loadOnce()
	if err != nil {
		bench.Fatal(err)
	}
	for bench.Loop() {
		index.Suggest("невский")
	}
}
