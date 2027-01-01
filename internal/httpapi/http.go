package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"os"
	"sync"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/pictures"
)

// New works without an illustrator, a biographer and purposes: houses then only
// have photos and what their names tell, and architects only have works. The
// code of the owner allows to remove all drawings. Without visitors anyone can
// start a drawing.
// New is retained for the explicit compatibility/staged path and its
// regression tests. The production binary must use NewOwnerOnlyDefault.
func New(index *houses.Index, illustrator Illustrator, biographer Biographer, purposes Purposes, ownerCode string, visitors *auth.Service, maps ...*citymap.Map) http.Handler {
	// Default off during coordinated UI rollout. Unexpected nonempty values
	// fail private, rather than accidentally exposing project data.
	flag := os.Getenv("OWNER_ONLY_ENABLED")
	return newAPI(index, illustrator, biographer, purposes, ownerCode, visitors, flag != "" && flag != "false", maps...)
}

// OwnerOnlyEnabled is shared with production feature admission. In
// break-glass compatibility mode automatic owner-only paid work must be off.
func OwnerOnlyEnabled() bool { return auth.OwnerOnlyEnabled() }

// NewOwnerOnlyDefault is the actual production constructor. Default private
// without requiring Railway variable access; only explicit emergency off
// restores the prior compatible data API. Existing owner sessions stay valid.
func NewOwnerOnlyDefault(index *houses.Index, illustrator Illustrator, biographer Biographer, purposes Purposes, ownerCode string, visitors *auth.Service, maps ...*citymap.Map) http.Handler {
	configured, public := publicReadMode()
	public = public && visitors != nil && len(visitors.OwnerProviderNames()) == 1
	// A configured public switch never selects the old compatibility mode.
	return newAPIMode(index, illustrator, biographer, purposes, ownerCode, visitors, OwnerOnlyEnabled() || configured, public, configuredPublicMedia(public), maps...)
}

func newAPI(index *houses.Index, illustrator Illustrator, biographer Biographer, purposes Purposes, ownerCode string, visitors *auth.Service, onlyOwner bool, maps ...*citymap.Map) http.Handler {
	return newAPIMode(index, illustrator, biographer, purposes, ownerCode, visitors, onlyOwner, false, nil, maps...)
}

func newAPIMode(index *houses.Index, illustrator Illustrator, biographer Biographer, purposes Purposes, ownerCode string, visitors *auth.Service, onlyOwner, publicRead bool, media *publicMedia, maps ...*citymap.Map) http.Handler {
	onlyOwner = onlyOwner || publicRead
	mux := http.NewServeMux()
	lookup := houseLookup{legacy: index}
	if len(maps) > 0 {
		lookup.maps = maps[0]
	}
	photoLookup := func(id string) (*houses.Photo, bool) {
		if lookup.maps != nil && houses.MapHouseID(id) {
			return lookup.maps.Photo(id)
		}
		if index == nil {
			return nil, false
		}
		return index.Photo(id)
	}
	mux.HandleFunc("GET /test", func(writer http.ResponseWriter, request *http.Request) {
		writer.Write([]byte("test"))
	})
	mux.HandleFunc("GET /v1/house", func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		if !query.Has("address") {
			writeJSON(writer, http.StatusBadRequest, map[string]any{
				"message": map[string]string{
					"address": "Missing required parameter in the JSON body or the post body or the query string",
				},
			})
			return
		}
		address := query.Get("address")
		house, ok := index.Find(address)
		if !ok {
			log.Printf("house not found or ambiguous: address=%.256q", address)
			writeJSON(writer, http.StatusInternalServerError, map[string]any{
				"message": map[string]string{"Error": "Could not get information at this address: " + address},
			})
			return
		}
		attribute(writer)
		described := describe(illustrator, purposes, house)
		if lookup.maps != nil {
			described = lookup.maps.ProjectUnifiedLegacy(described)
		}
		if ownerSessionStatus(visitors, request) == http.StatusOK {
			described.PhotoReference = houses.PublishedPhotoReference(described.Photo)
		}
		writeJSON(writer, http.StatusOK, described)
	})
	mux.HandleFunc("GET /v1/house/id/{id}", exactLegacyHouse(index, illustrator, purposes, lookup.maps, visitors))
	mux.HandleFunc("OPTIONS /v1/house/id/{id}", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("GET /v1/suggest", func(writer http.ResponseWriter, request *http.Request) {
		attribute(writer)
		// The dataset only changes with a new version of the server.
		writer.Header().Set("Cache-Control", "public, max-age=3600")
		writeJSON(writer, http.StatusOK, map[string]any{
			"suggestions": index.Suggest(request.URL.Query().Get("q")),
		})
	})
	mux.HandleFunc("GET /v1/house/nearby", nearby(index, illustrator, purposes))
	mux.HandleFunc("GET /v1/architect", architect(index, illustrator, purposes))
	mux.HandleFunc("GET /v1/architect/biography", biography(index, biographer, visitors))
	mux.HandleFunc("POST /v1/architect/biography", biography(index, biographer, visitors))
	mux.HandleFunc("OPTIONS /v1/architect/biography", preflight("GET, HEAD, POST, OPTIONS"))
	photos := newPhotoProxy(photoLookup)
	inventory := mediaInventory{legacy: index, maps: lookup.maps, photos: photos, publicMedia: media}
	if local, ok := illustrator.(interface{ MediaInventoryDirectory() string }); ok {
		inventory.drawingDir = local.MediaInventoryDirectory()
	}
	addMediaInventory(mux, visitors, inventory)

	mux.Handle("GET "+houses.PhotoPath+"{id}", photos)
	mux.HandleFunc("GET "+illustrationPath+"{id}", illustration(lookup, illustrator))
	drawingLock := &sync.Mutex{}
	startDrawing := startIllustration(lookup, illustrator, visitors, drawingLock)
	approximate := approximateHandler(lookup, illustrator, purposes, visitors, drawingLock)
	mux.HandleFunc("GET "+illustrationPath+"{id}/approximate", approximate)
	mux.HandleFunc("POST "+illustrationPath+"{id}/approximate", approximate)
	mux.HandleFunc("GET "+illustrationPath+"{id}/approximate/story", approximate)
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/approximate", preflight("GET, HEAD, POST, OPTIONS"))
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/approximate/story", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("POST "+illustrationPath+"{id}", startDrawing)
	mux.HandleFunc("GET "+illustrationPath+"{id}/beta", illustration(lookup, illustrator))
	mux.HandleFunc("POST "+illustrationPath+"{id}/beta", startDrawing)
	mux.HandleFunc("GET "+illustrationPath+"{id}/beta/story", illustrationStory(lookup, illustrator))
	geometry := geometryCanaryHandler(lookup, illustrator, visitors)
	mux.HandleFunc("GET "+illustrationPath+"{id}/geometry-canary", geometry)
	mux.HandleFunc("POST "+illustrationPath+"{id}/geometry-canary", geometry)
	mux.HandleFunc("GET "+illustrationPath+"{id}/geometry-canary/story", geometry)
	mux.HandleFunc("GET "+illustrationPath+"{id}/geometry-canary/status", geometry)
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/geometry-canary", preflight("GET, HEAD, POST, OPTIONS"))
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/geometry-canary/story", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/geometry-canary/status", preflight("GET, HEAD, OPTIONS"))

	mux.HandleFunc("GET "+illustrationPath+"{id}/story", illustrationStory(lookup, illustrator))
	mux.HandleFunc("POST /v1/illustrations/reset", resetIllustrations(illustrator, ownerCode))
	mux.HandleFunc("OPTIONS /v1/illustrations/reset", preflight("POST, OPTIONS"))
	mux.HandleFunc("GET /v1/illustrations/problems", illustrationProblems(illustrator, visitors))
	mux.HandleFunc("OPTIONS /v1/illustrations/problems", preflight("GET, HEAD, OPTIONS"))
	addAIExpenses(mux, illustrator, visitors)
	addMskPhotoExperiment(mux, illustrator, visitors, lookup.maps)
	addMskPhotoExperimentV2(mux, illustrator, visitors, lookup.maps)
	addMskSmartExperiment(mux, illustrator, visitors, lookup.maps)
	addMskPhotoReview(mux, visitors, lookup.maps, photos, pictures.CommonsFile)
	mux.HandleFunc("GET /v1/illustrations/stats", illustrationStats(illustrator, visitors))
	mux.HandleFunc("OPTIONS /v1/illustrations/stats", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("GET /v1/illustrations/mine", userIllustrations(lookup, illustrator, visitors))
	mux.HandleFunc("OPTIONS /v1/illustrations/mine", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("GET "+purposePath+"{id}", purpose(index, purposes))
	mux.HandleFunc("POST "+purposePath+"{id}", startPurpose(index, purposes, visitors))
	mux.HandleFunc("OPTIONS "+purposePath+"{id}", preflight("GET, HEAD, POST, OPTIONS"))
	mux.HandleFunc("GET /v1/version", version)
	addAuth(mux, visitors, onlyOwner, publicRead)
	mux.HandleFunc("POST /{$}", dialogflow)
	mux.HandleFunc("OPTIONS /test", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS /v1/house", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS /v1/house/nearby", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS /v1/architect", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS /v1/suggest", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+houses.PhotoPath+"{id}", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}", preflight("GET, HEAD, POST, OPTIONS"))
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/story", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/beta", preflight("GET, HEAD, POST, OPTIONS"))
	mux.HandleFunc("OPTIONS "+illustrationPath+"{id}/beta/story", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS /v1/version", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS /{$}", preflight("POST, OPTIONS"))

	if len(maps) > 0 && maps[0] != nil {
		addCityMap(mux, maps[0], illustrator, purposes, visitors)
		addUnifiedResearch(mux, maps[0], index, purposes, visitors, illustrator)
	}
	handler := http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Access-Control-Allow-Origin", "*")
		switch request.URL.Path {
		case "/v1/house", "/v1/suggest", "/v1/house/nearby", "/v1/architect", "/v1/architect/biography":
			city := request.URL.Query().Get("city")
			if request.Method != http.MethodOptions && city != "" && city != "spb" {
				if !citymap.ValidCity(city) {
					writeError(writer, 400, "unsupported city")
					return
				}
				if citymap.MetroCity(city) && (len(maps) == 0 || maps[0] == nil || !maps[0].CityAvailable(city)) {
					writeError(writer, 404, "city unavailable")
					return
				}
				if request.URL.Path == "/v1/architect/biography" && (request.Method == http.MethodGet || request.Method == http.MethodHead || request.Method == http.MethodPost) {
					cityArchitectBiography(writer, request)
					return
				}
				if request.Method == http.MethodGet || request.Method == http.MethodHead {
					if request.URL.Path == "/v1/architect" {
						var cityMap *citymap.Map
						if len(maps) > 0 {
							cityMap = maps[0]
						}
						cityArchitect(cityMap, illustrator, purposes)(writer, request)
						return
					}
					if request.URL.Path == "/v1/house/nearby" {
						var cityMap *citymap.Map
						if len(maps) > 0 {
							cityMap = maps[0]
						}
						cityNearby(cityMap, illustrator, purposes)(writer, request)
						return
					}
					if request.URL.Path == "/v1/suggest" {
						suggestions := []citymap.SearchSuggestion{}
						if len(maps) > 0 && maps[0] != nil {
							suggestions = maps[0].Suggest(city, request.URL.Query().Get("q"))
						}
						mapCityAttribution(writer, city)
						writer.Header().Set("Cache-Control", "public, max-age=3600")
						writeJSON(writer, 200, map[string]any{"suggestions": suggestions})
						return
					}
					if request.URL.Path == "/v1/house" {
						if !request.URL.Query().Has("address") {
							writeError(writer, 400, "address required")
							return
						}
						if len(maps) > 0 && maps[0] != nil {
							if d, ok := maps[0].Lookup(city, request.URL.Query().Get("address")); ok {
								mapCityAttribution(writer, city)
								writer.Header().Set("Cache-Control", "no-store")
								if h, ok := d.House.(houses.House); ok {
									if candidate, yes := maps[0].ApproximateCandidate(d); yes {
										h = candidate
									}
									if ownerSessionStatus(visitors, request) == http.StatusOK {
										h.PhotoReference = maps[0].OwnerPhotoReference(d, h)
									}
									writeJSON(writer, 200, describe(illustrator, purposes, h))
								} else {
									writeError(writer, 404, "no building card")
								}
								return
							}
						}
						writeError(writer, 404, "no unique matching building in this city")
						return
					}
				}
				writeError(writer, 404, "legacy address or architect search is unavailable in this city")
				return
			}
		}
		mux.ServeHTTP(writer, request)
	})
	if publicRead {
		if media != nil {
			media.lookup = func(rec publicMediaRecord) (houses.House, bool) {
				if rec.City == "spb" {
					return lookup.ByID(rec.HouseID)
				}
				if lookup.maps == nil {
					return houses.House{}, false
				}
				d, ok := lookup.maps.Detail(rec.City, rec.FeatureID)
				if !ok {
					return houses.House{}, false
				}
				h, ok := d.House.(houses.House)
				return h, ok
			}
		}
		var reads *cityLocalReads
		if lookup.maps != nil {
			reads = &cityLocalReads{m: lookup.maps, illustrator: illustrator, purposes: purposes}
		}
		return publicReadOnlyHandlerWithCityReads(handler, ownerOnlyHandler(handler, visitors), visitors, media, index, reads)
	}
	if onlyOwner {
		return ownerOnlyHandler(handler, visitors)
	}
	// During staged deployment, existing owner-authenticated requests must
	// already stop populating browser/CDN public caches.
	return ownerPrivacyCompatibility(handler, visitors)
}

type houseByID interface {
	ByID(string) (houses.House, bool)
}
type houseLookup struct {
	legacy *houses.Index
	maps   *citymap.Map
}

func (lookup houseLookup) ByID(id string) (houses.House, bool) {
	if houses.MapHouseID(id) {
		if lookup.maps == nil {
			return houses.House{}, false
		}
		return lookup.maps.HouseByID(id)
	}
	if lookup.legacy == nil {
		return houses.House{}, false
	}
	return lookup.legacy.ByID(id)
}

func attribute(writer http.ResponseWriter) {
	writer.Header().Set("X-Data-Attribution", "(c) how-old-is-this.house, 2024; ODbL 1.0")
	writer.Header().Set("Access-Control-Expose-Headers", "X-Data-Attribution")
}

func preflight(methods string) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Allow", methods)
		writer.Header().Set("Access-Control-Allow-Methods", methods)
		writer.Header().Set("Access-Control-Allow-Headers", "Authorization, Content-Type, "+paidIntentHeader)
		writer.WriteHeader(http.StatusNoContent)
	}
}

func writeJSON(writer http.ResponseWriter, status int, payload any) {
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.WriteHeader(status)
	json.NewEncoder(writer).Encode(payload)
}
