package httpapi

import (
	"log"
	"net/http"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

// Biographer writes about architects.
type Biographer interface {
	// Look never starts a biography, Start does.
	Look(name string, works []houses.House) (*pictures.Biography, pictures.Status, error)
	Start(name string, works []houses.House, unlimited bool) (*pictures.Biography, pictures.Status, error)
}

// biography answers like an illustration: 202 while the AI is at work and 204
// when nobody has asked for it. Only POST by a visitor who has signed in starts
// a new one, which costs money. Without visitors anyone can.
func biography(index *houses.Index, biographer Biographer, visitors *auth.Service) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		name := request.URL.Query().Get("name")
		if name == "" {
			writeError(writer, http.StatusBadRequest, "name is required")
			return
		}
		// Only names from the dataset, so that nobody orders other texts.
		works := index.Works(name)
		if len(works) == 0 {
			writeError(writer, http.StatusNotFound, "No biography")
			return
		}
		// A real, source-backed profile is available without generating anything.
		if found := curatedBiography(name); found != nil {
			writeJSON(writer, http.StatusOK, found)
			return
		}
		if biographer == nil {
			writeError(writer, http.StatusNotFound, "No biography")
			return
		}
		found, status, err := biographer.Look(name, works)
		if err == nil && status == pictures.Absent && request.Method == http.MethodPost {
			owner := false
			if visitors != nil {
				token, _ := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
				if _, ok := visitors.User(token); !ok {
					writeError(writer, http.StatusUnauthorized, "Sign in to get a biography")
					return
				}
				owner = visitors.Owner(token)
			}
			if !explicitPaidAdmission(writer, request) {
				return
			}
			found, status, err = biographer.Start(name, works, owner)
		}
		if err != nil {
			log.Printf("biography of %.100q: %v", name, err)
		}
		switch status {
		case pictures.Ready:
			writeJSON(writer, http.StatusOK, found)
		case pictures.Drawing:
			writer.Header().Set("Retry-After", "3")
			writeJSON(writer, http.StatusAccepted, map[string]string{"status": "writing"})
		case pictures.Absent:
			writer.WriteHeader(http.StatusNoContent)
		case pictures.Unknown:
			writeError(writer, http.StatusNotFound, "Too little is known about the architect")
		case pictures.Limited:
			writeError(writer, http.StatusTooManyRequests, "No more biographies today")
		default:
			writeError(writer, http.StatusBadGateway, "Could not write the biography")
		}
	}
}
