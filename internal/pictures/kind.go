package pictures

import (
	"slices"
	"strings"
	"unicode"

	"github.com/steria-team/steria/internal/houses"
)

// kind is what stands at the address. Most are buildings, but the dataset also
// has bridges and monuments, which have neither floors nor a facade.
type kind struct {
	// search is added to the query for photos.
	search string
	// rule tells the models what to describe. Empty for buildings.
	rule string
	// whole opens the prompt: a picture must not cut anything off.
	whole string
	// plain is the last resort when the painter refuses: nothing in it can
	// offend a filter.
	plain string
}

var (
	building = kind{
		search: "фасад здания",
		whole:  "Всё здание целиком, от земли до верхушки, вокруг много воздуха:",
		plain:  "вид с угла улицы на городское здание целиком: ровные ряды окон, карниз, скатная крыша, спокойный фасад",
	}
	bridge = kind{
		search: "вид моста",
		whole:  "Весь мост целиком, от берега до берега, вокруг много воздуха:",
		rule:   "Это мост, а не дом. Вместо этажей, стен и крыши опиши пролёты и их форму, опоры, перила, фонари, украшения, материал, воду или дорогу под мостом. Ракурс выбери сбоку, с берега или вдоль моста.",
		plain:  "вид сбоку с набережной на городской мост целиком: спокойный изгиб пролёта, каменные опоры, перила, фонари, отражение в воде",
	}
	monument = kind{
		search: "вид памятника",
		whole:  "Весь памятник целиком, от земли до верхушки, вокруг много воздуха:",
		rule:   "Это памятник, а не дом. Вместо этажей, стен и крыши опиши форму и высоту, постамент, фигуры, материал, площадку вокруг.",
		plain:  "вид с дорожки на высокий гранитный памятник целиком: ступени, постамент, деревья вокруг",
	}
)

// kindOf goes by the name: the dataset has no other sign.
func kindOf(house houses.House) kind {
	words := strings.FieldsFunc(strings.ToLower(house.Name), func(char rune) bool {
		return !unicode.IsLetter(char)
	})
	has := func(wanted ...string) bool {
		return slices.ContainsFunc(words, func(word string) bool { return slices.Contains(wanted, word) })
	}
	switch {
	// Those that are only near a bridge or named after one.
	case has("дом", "дома", "здание", "здания", "кафе", "магазин", "магазины", "жилой", "комплекс", "институт", "павильон", "гостиница", "станция", "музей", "завод", "церковь", "часовня"):
		return building
	case has("мост", "мосты", "мостик", "путепровод", "виадук"):
		return bridge
	case has("памятник", "обелиск", "монумент", "стела"):
		return monument
	}
	return building
}
