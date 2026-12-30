package httpapi

import (
	"log"
	"net/http"
	"strconv"

	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

const illustrationPath = "/v1/illustration/"

// Illustrator draws houses that have no photo.
type Illustrator interface {
	Get(house houses.House) ([]byte, pictures.Status, error)
}

// illustrate adds the address of the drawing to a house without a photo.
func illustrate(illustrator Illustrator, house houses.House) houses.House {
	if illustrator != nil && house.Photo == nil {
		house.Illustration = illustrationPath + house.ID()
	}
	return house
}

// illustration answers 202 while the picture is being drawn.
func illustration(index *houses.Index, illustrator Illustrator) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		header := writer.Header()
		header.Set("Cache-Control", "no-store")
		house, ok := index.ByID(request.PathValue("id"))
		if !ok || house.Photo != nil || illustrator == nil {
			writeError(writer, http.StatusNotFound, "No such picture")
			return
		}
		picture, status, err := illustrator.Get(house)
		if err != nil {
			log.Printf("picture of %s: %v", house.Address, err)
		}
		switch status {
		case pictures.Ready:
			header.Set("Content-Type", "image/jpeg")
			header.Set("Content-Length", strconv.Itoa(len(picture)))
			header.Set("X-Content-Type-Options", "nosniff")
			header.Set("Cache-Control", "public, max-age=86400")
			writer.Write(picture)
		case pictures.Drawing:
			header.Set("Retry-After", "3")
			writeJSON(writer, http.StatusAccepted, map[string]string{"status": "drawing"})
		case pictures.Unknown:
			writeError(writer, http.StatusNotFound, "Too little is known about the house")
		case pictures.Limited:
			writeError(writer, http.StatusTooManyRequests, "No more pictures today")
		default:
			writeError(writer, http.StatusBadGateway, "Could not draw the picture")
		}
	}
}
