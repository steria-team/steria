package httpapi

import (
	"log"
	"net/http"
	"os"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

const purposePath = "/v1/purpose/"

// Purposes finds out what houses are used for.
type Purposes interface {
	// Look never spends money, Start does.
	Look(house houses.House) (*houses.Purpose, pictures.Status)
	Start(house houses.House, unlimited bool) (*houses.Purpose, pictures.Status, error)
}

// describe adds to a house what the server knows besides the dataset.
func describe(illustrator Illustrator, purposes Purposes, house houses.House) houses.House {
	if house.RequiresLicensedPhoto() {
		return illustrate(illustrator, house)
	}
	house = citymap.LegacyApproximateCandidate(house)
	house.Purpose = house.KnownPurpose()
	if purposes != nil {
		found, status := purposes.Look(house)
		house.Purpose = found
		switch status {
		case pictures.Absent, pictures.Drawing, pictures.Failed:
			house.PurposeURL = purposePath + house.ID()
		}
	}
	if os.Getenv("MAP_CANONICAL_FACTS_ENABLED") != "false" {
		house.BuildingFacts = houses.LegacyBuildingFacts(house)
	}
	return illustrate(illustrator, house)
}

// purpose answers 202 while an AI is searching and 204 when nobody has asked.
func purpose(index *houses.Index, purposes Purposes) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		house, ok := index.ByID(request.PathValue("id"))
		if !ok || purposes == nil {
			writePurpose(writer, nil, pictures.Unknown)
			return
		}
		found, status := purposes.Look(house)
		writePurpose(writer, found, status)
	}
}

// startPurpose lets only signed-in visitors spend money. The owner has no
// limits.
func startPurpose(index *houses.Index, purposes Purposes, visitors *auth.Service) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		house, ok := index.ByID(request.PathValue("id"))
		if !ok || purposes == nil {
			writePurpose(writer, nil, pictures.Unknown)
			return
		}
		found, status := purposes.Look(house)
		if status == pictures.Absent {
			owner := false
			if visitors != nil {
				token, _ := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
				if _, ok := visitors.User(token); !ok {
					writer.Header().Set("Cache-Control", "no-store")
					writeError(writer, http.StatusUnauthorized, "Sign in to ask about the house")
					return
				}
				owner = visitors.Owner(token)
			}
			if !explicitPaidAdmission(writer, request) {
				return
			}
			var err error
			if found, status, err = purposes.Start(house, owner); err != nil {
				log.Printf("purpose of %s: %v", house.Address, err)
			}
		}
		writePurpose(writer, found, status)
	}
}

func writePurpose(writer http.ResponseWriter, found *houses.Purpose, status pictures.Status) {
	writer.Header().Set("Cache-Control", "no-store")
	switch status {
	case pictures.Ready:
		if os.Getenv("MAP_CANONICAL_FACTS_ENABLED") == "false" {
			writeJSON(writer, http.StatusOK, found)
			return
		}
		facts := houses.LegacyBuildingFacts(houses.House{Purpose: found})
		writeJSON(writer, http.StatusOK, struct {
			*houses.Purpose
			BuildingFacts map[string]houses.BuildingFact `json:"building_facts"`
		}{found, map[string]houses.BuildingFact{"purpose": facts["purpose"], "original_purpose": facts["original_purpose"]}})
	case pictures.Drawing:
		writer.Header().Set("Retry-After", "3")
		writeJSON(writer, http.StatusAccepted, map[string]string{"status": "searching"})
	case pictures.Absent:
		writer.WriteHeader(http.StatusNoContent)
	case pictures.Unknown:
		writeError(writer, http.StatusNotFound, "The purpose of the house is not known")
	case pictures.Limited:
		writeError(writer, http.StatusTooManyRequests, "No more searches today")
	default:
		writeError(writer, http.StatusBadGateway, "Could not find out the purpose")
	}
}
