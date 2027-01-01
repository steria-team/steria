package pictures

import (
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
)

// City is the look shared by all pictures of one city. A new city needs only
// a new value in Cities. The texts are short because the image model takes
// maxPrompt characters for the style and the building together.
type City struct {
	// Name is what the text model is told, in Russian like the dataset.
	Name string
	// Search names the city in a search for photos, in the language of its web.
	Search string
	// Look is the technique, palette and light.
	Look string
}

// frame is the same for every city, so that the cards look like one series.
const frame = "Без надписей, вывесок и рамки."

var Cities = map[string]City{
	"msk":     {Name: "Москва, Россия", Search: "Москва", Look: "Архитектурная акварель с тонкой тушью, естественные цвета, мягкое дневное освещение."},
	"bangkok": {Name: "Бангкок, Таиланд / Bangkok", Search: "Bangkok", Look: "Архитектурная акварель с тонкой тушью, естественные цвета, тропическое дневное освещение."},
	"samui":   {Name: "Самуи, Таиланд / Koh Samui", Search: "Koh Samui", Look: "Архитектурная акварель с тонкой тушью, естественные цвета, тропическое дневное освещение."},
	"nyc":     {Name: "Нью-Йорк, Манхэттен, США / New York", Search: "New York", Look: "Архитектурная акварель с тонкой тушью, естественные цвета, мягкое дневное освещение."},
	"spb": {
		Name: "Санкт-Петербург",
		Look: "Акварель с тонкой тушью, как старая открытка Петербурга: цвета настоящие, приглушённые, " +
			"северное небо, мокрая мостовая.",
	},
}

// drawingCity keeps the catalogue/cache identity intact while naming the
// actual town throughout the common photo, study and drawing pipeline.
func drawingCity(fallback City, house houses.House) City {
	if !house.RequiresLicensedPhoto() {
		return fallback
	}
	city := Cities[house.CityID]
	if house.CityID == "msk" && house.DistrictID == citymap.MytishchiLocality {
		city.Name, city.Search = "Мытищи, Московская область, Россия", "Мытищи"
	}
	return city
}
