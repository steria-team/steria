package httpapi

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"log"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

const illustrationPath = "/v1/illustration/"

// wrongCodePause slows down guessing. Tests shorten it.
var wrongCodePause = time.Second

// Illustrator draws houses.
type Illustrator interface {
	// Look never starts a drawing, Start does.
	Look(house houses.House) (pictures.Picture, error)
	Start(house houses.House, user string, unlimited bool) (pictures.Picture, error)
	// Follow and Orders are about the drawings of one user.
	Follow(house houses.House, user string) error
	Orders(user string) ([]pictures.Order, error)
	Story(house houses.House) (*pictures.Story, error)
	Reset() (int, error)
	// Stats adds the costs only if asked.
	Stats(costs bool) pictures.Stats
}

// BetaIllustrator supports the experimental drawing alongside the existing one.
// Keeping the extension optional preserves embedders that implement Illustrator.
type BetaIllustrator interface {
	LookBeta(houses.House) (pictures.Picture, error)
	StartPair(houses.House, string, bool) (pictures.Picture, error)
	StartBeta(houses.House, string, bool) (pictures.Picture, error)
	StoryBeta(houses.House) (*pictures.Story, error)
}

func betaAvailable(illustrator Illustrator) bool {
	if _, ok := illustrator.(BetaIllustrator); !ok {
		return false
	}
	if settings, ok := illustrator.(interface{ BetaEnabled() bool }); ok {
		return settings.BetaEnabled()
	}
	return true
}

func isBeta(request *http.Request) bool {
	return strings.HasSuffix(request.URL.Path, "/beta") || strings.HasSuffix(request.URL.Path, "/beta/story")
}

func lookDrawing(illustrator Illustrator, house houses.House, beta bool) (pictures.Picture, error) {
	if !house.CanGenerateIllustration() {
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	if beta {
		if !betaAvailable(illustrator) {
			return pictures.Picture{Status: pictures.Unknown}, nil
		}
		if pair, ok := illustrator.(BetaIllustrator); ok {
			return pair.LookBeta(house)
		}
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	return illustrator.Look(house)
}

func startDrawing(illustrator Illustrator, house houses.House, user string, owner, beta bool) (pictures.Picture, error) {
	if !house.CanGenerateIllustration() {
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	if !betaAvailable(illustrator) {
		if beta {
			return pictures.Picture{Status: pictures.Unknown}, nil
		}
		return illustrator.Start(house, user, owner)
	}
	if pair, ok := illustrator.(BetaIllustrator); ok {
		if beta {
			return pair.StartBeta(house, user, owner)
		}
		return pair.StartPair(house, user, owner)
	}
	if beta {
		return pictures.Picture{Status: pictures.Unknown}, nil
	}
	return illustrator.Start(house, user, owner)
}

// illustrate adds the address of the drawing to a house. The edition makes
// browsers forget the previous drawing.
func illustrate(illustrator Illustrator, house houses.House) houses.House {
	house = illustrateApproximate(illustrator, house)
	if illustrator != nil && house.CanGenerateIllustration() {
		place := drawingPlace(house)
		house.Illustration = illustrationPath + house.ID() + "?v=" + pictures.Edition + place
		if betaAvailable(illustrator) {
			house.IllustrationBeta = illustrationPath + house.ID() + "/beta?v=" + pictures.BetaEdition + place
		}
	}
	return house
}

// drawingPlace adds the contour to the address of a drawing: the identifier
// alone does not lead back to a map building without a photo.
func drawingPlace(house houses.House) string {
	if !house.RequiresLicensedPhoto() || house.Photo != nil {
		return ""
	}
	return "&" + url.Values{"city": {house.CityID}, "feature_id": {house.FeatureID}}.Encode()
}

// findDrawn returns the house of the identifier. The contour is checked against
// it, so a wrong one finds nothing.
func findDrawn(index houseByID, id, city, feature string) (houses.House, bool) {
	house, ok := index.ByID(id)
	if !ok && feature != "" {
		if lookup, yes := index.(approximateLookup); yes {
			return lookup.ApproximateByID(id, city, feature)
		}
	}
	return house, ok
}

func drawnHouse(index houseByID, request *http.Request) (houses.House, bool) {
	query := request.URL.Query()
	return findDrawn(index, request.PathValue("id"), query.Get("city"), query.Get("feature_id"))
}

// illustration answers 202 while the picture is being drawn and 204 when nobody
// has asked for it. Only POST starts a drawing, which costs money.
func illustration(index houseByID, illustrator Illustrator) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		house, ok := drawnHouse(index, request)
		if !ok || illustrator == nil {
			writeError(writer, http.StatusNotFound, "No such picture")
			return
		}
		var picture pictures.Picture
		var err error
		if request.Method == http.MethodPost {
			picture, err = lookDrawing(illustrator, house, isBeta(request))
			if err == nil && picture.Status == pictures.Absent {
				if !explicitPaidAdmission(writer, request) {
					return
				}
				picture, err = startDrawing(illustrator, house, "", false, isBeta(request))
			}
		} else {
			picture, err = lookDrawing(illustrator, house, isBeta(request))
		}
		writeIllustration(writer, request, house, picture, err)
	}
}

func writeIllustration(writer http.ResponseWriter, request *http.Request, house houses.House, picture pictures.Picture, err error) {
	header := writer.Header()
	header.Set("Cache-Control", "no-store")
	if err != nil {
		log.Printf("picture of %s: %v", house.Address, err)
	}
	switch picture.Status {
	case pictures.Ready:
		header.Set("Content-Type", "image/jpeg")
		header.Set("X-Content-Type-Options", "nosniff")
		header.Set("Cache-Control", "no-cache")
		// The same address gets a new drawing after a reset, so browsers ask
		// each time, but load only what has changed.
		sum := sha256.Sum256(picture.File)
		header.Set("ETag", `"`+hex.EncodeToString(sum[:8])+`"`)
		http.ServeContent(writer, request, "", time.Time{}, bytes.NewReader(picture.File))
	case pictures.Drawing:
		header.Set("Retry-After", "3")
		writeJSON(writer, http.StatusAccepted, map[string]string{"status": "drawing", "stage": string(picture.Stage)})
	case pictures.Absent:
		writer.WriteHeader(http.StatusNoContent)
	case pictures.Unknown:
		writeError(writer, http.StatusNotFound, "Too little is known about the house")
	case pictures.Limited:
		writeError(writer, http.StatusTooManyRequests, "No more pictures today")
	default:
		writeError(writer, http.StatusBadGateway, "Could not draw the picture")
	}
}

// illustrationStory tells how a finished drawing was made.
func illustrationStory(index houseByID, illustrator Illustrator) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		house, ok := drawnHouse(index, request)
		if !ok || illustrator == nil || !house.CanGenerateIllustration() {
			writeError(writer, http.StatusNotFound, "No such picture")
			return
		}
		var story *pictures.Story
		var err error
		if isBeta(request) {
			pair, ok := illustrator.(BetaIllustrator)
			if !ok || !betaAvailable(illustrator) {
				writeError(writer, http.StatusNotFound, "No such picture")
				return
			}
			story, err = pair.StoryBeta(house)
		} else {
			story, err = illustrator.Story(house)
		}
		if err != nil {
			log.Printf("story of %s: %v", house.Address, err)
			writeError(writer, http.StatusInternalServerError, "Could not read the story")
			return
		}
		if story == nil {
			writeError(writer, http.StatusNotFound, "There is no drawing yet")
			return
		}
		writeJSON(writer, http.StatusOK, story)
	}
}

// resetIllustrations removes all drawings for whoever knows the code of the
// owner. An empty code turns this off.
func resetIllustrations(illustrator Illustrator, code string) http.HandlerFunc {
	var guess sync.Mutex
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		if illustrator == nil || code == "" {
			writeError(writer, http.StatusNotFound, "Reset is turned off")
			return
		}
		var body struct{ Code string }
		if err := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 1<<10)).Decode(&body); err != nil {
			writeError(writer, http.StatusBadRequest, "Expected JSON with a code")
			return
		}
		given, want := sha256.Sum256([]byte(body.Code)), sha256.Sum256([]byte(code))
		if subtle.ConstantTimeCompare(given[:], want[:]) != 1 {
			// One wrong code a second for all visitors together.
			guess.Lock()
			time.Sleep(wrongCodePause)
			guess.Unlock()
			writeError(writer, http.StatusForbidden, "Wrong code")
			return
		}
		removed, err := illustrator.Reset()
		if err != nil {
			log.Printf("reset of the drawings: %v", err)
			writeError(writer, http.StatusInternalServerError, "Could not remove all drawings")
			return
		}
		log.Printf("reset: %d drawings removed", removed)
		writeJSON(writer, http.StatusOK, map[string]int{"removed": removed})
	}
}

// illustrationStats shows the costs and the problems only to the owner.
func illustrationStats(illustrator Illustrator, visitors *auth.Service) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		if illustrator == nil {
			writeError(writer, http.StatusNotFound, "Houses are not drawn")
			return
		}
		token, _ := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
		writeJSON(writer, http.StatusOK, illustrator.Stats(visitors != nil && visitors.Owner(token)))
	}
}

// userIllustrations lists the drawings that a signed-in visitor has asked for.
func userIllustrations(index houseByID, illustrator Illustrator, visitors *auth.Service) http.HandlerFunc {
	statuses := map[pictures.Status]string{
		pictures.Ready: "ready", pictures.Drawing: "drawing", pictures.Unknown: "unknown", pictures.Failed: "failed",
	}
	type item struct {
		House   houses.House   `json:"house"`
		Status  string         `json:"status"`
		Stage   pictures.Stage `json:"stage,omitempty"`
		At      time.Time      `json:"at"`
		Variant string         `json:"variant,omitempty"`
	}
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		if illustrator == nil || visitors == nil {
			writeError(writer, http.StatusNotFound, "There are no lists of drawings")
			return
		}
		token, _ := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
		user, ok := visitors.User(token)
		if !ok {
			writeError(writer, http.StatusUnauthorized, "Sign in to see your drawings")
			return
		}
		orders, err := illustrator.Orders(user)
		if err != nil {
			log.Printf("drawings of a user: %v", err)
			writeError(writer, http.StatusInternalServerError, "Could not read the drawings")
			return
		}
		items := []item{}
		for _, order := range orders {
			// The dataset may have lost the house since then.
			house, ok := findDrawn(index, order.House, order.City, order.FeatureID)
			if order.Variant == "approximate" {
				if lookup, yes := index.(approximateLookup); yes {
					house, ok = lookup.ApproximateByID(order.House, order.City, order.FeatureID)
				}
			}
			if ok {
				items = append(items, item{House: illustrate(illustrator, house), Status: statuses[order.Status], Stage: order.Stage, At: order.At, Variant: order.Variant})
			}
		}
		attribute(writer)
		writeJSON(writer, http.StatusOK, map[string]any{"drawings": items})
	}
}
