package pictures

// City is the look shared by all pictures of one city. A new city needs only
// a new value in Cities.
type City struct {
	// Name is what the text model is told, in Russian like the dataset.
	Name string
	// Look is the technique, palette and light.
	Look string
	// Neutral is the scene drawn when nothing is known about a building.
	Neutral string
}

// Frame is the same for every city, so that the cards look like one series.
const Frame = "The whole building seen from across the street at eye level, slight three-quarter angle, " +
	"filling about two thirds of the frame, with a strip of sky above and of street below. Horizontal 4:3 picture " +
	"that runs to the edges, without a border. A few small, sketchy passers-by at most, no cars in the foreground. " +
	"No lettering anywhere: no signs, captions, house numbers, signature or watermark."

var Cities = map[string]City{
	"spb": {
		Name: "Санкт-Петербург",
		Look: "Watercolour with fine ink lines, in the spirit of old St Petersburg postcards. " +
			"Muted ochre, grey-blue and granite grey, visible paper grain, loose washes, precise ink on the facade. " +
			"Low northern sky, soft diffuse light, wet paving that reflects the building faintly.",
		Neutral: "A quiet St Petersburg street or embankment in haze: only faint, unfinished outlines of rooftops " +
			"far away, granite paving and a large sky. No building is distinct enough to be taken for a real one.",
	},
}
