package pictures

// City is the look shared by all pictures of one city. A new city needs only
// a new value in Cities. The texts are short because the image model takes
// maxPrompt characters for the style and the building together.
type City struct {
	// Name is what the text model is told, in Russian like the dataset.
	Name string
	// Look is the technique, palette and light.
	Look string
	// Neutral is the scene drawn when nothing is known about a building.
	Neutral string
}

// frame is the same for every city, so that the cards look like one series.
const frame = "Всё здание целиком, вид с другой стороны улицы, чуть сбоку. Без надписей, вывесок и рамки."

var Cities = map[string]City{
	"spb": {
		Name: "Санкт-Петербург",
		Look: "Акварель с тонкой тушью, старая открытка Петербурга: приглушённые охра, серо-голубой, гранит, " +
			"низкое северное небо, мягкий свет, мокрая мостовая.",
		Neutral: "Пустынная гранитная набережная в тумане, вдали едва намеченные силуэты крыш, большое небо. " +
			"Ни одного узнаваемого здания. Без надписей и рамки.",
	},
}
