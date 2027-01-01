package httpapi

import (
	"encoding/json"
	"log"
	"net/http"
	"strings"
	"sync"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/pictures"
)

// CallbackPath is registered with the providers as the redirect address.
const CallbackPath = "/v1/auth/callback"

// addAuth serves the sign-in. Without a service there are no providers and
// everything is open.
func addAuth(mux *http.ServeMux, visitors *auth.Service, onlyOwner, guestReads bool) {
	mux.HandleFunc("GET /v1/auth", func(writer http.ResponseWriter, request *http.Request) {
		names := []string{}
		if visitors != nil {
			names = visitors.Providers()
		}
		if onlyOwner {
			names = []string{}
			if visitors != nil {
				names = visitors.OwnerProviderNames()
			}
			privateOwnerHeaders(writer.Header())
			body := map[string]any{"providers": names, "owner_only": true}
			if guestReads {
				body["guest_read_only"] = true
			}
			writeJSON(writer, http.StatusOK, body)
			return
		}
		writer.Header().Set("Cache-Control", "no-cache")
		writeJSON(writer, http.StatusOK, map[string]any{"providers": names})
	})
	mux.HandleFunc("OPTIONS /v1/auth", preflight("GET, HEAD, OPTIONS"))
	// Availability is independent of the rollout flag: the client can
	// verify an existing owner session before the server is made private.
	mux.HandleFunc("GET /v1/auth/owner", func(w http.ResponseWriter, r *http.Request) {
		privateOwnerHeaders(w.Header())
		if status := ownerSessionStatus(visitors, r); status != http.StatusOK {
			writeOwnerGateDenied(w, status)
			return
		}
		writeJSON(w, http.StatusOK, map[string]bool{"owner": true})
	})
	mux.HandleFunc("OPTIONS /v1/auth/owner", preflight("GET, HEAD, OPTIONS"))

	if visitors == nil {
		return
	}
	mux.HandleFunc("GET /v1/auth/start", func(writer http.ResponseWriter, request *http.Request) {
		query := request.URL.Query()
		var page string
		var err error
		if onlyOwner {
			page, err = visitors.StartOwnerOnly(query.Get("provider"), query.Get("challenge"))
		} else {
			page, err = visitors.Start(query.Get("provider"), query.Get("challenge"))
		}
		if err != nil {
			writeError(writer, http.StatusBadRequest, "Expected a provider and a challenge")
			return
		}
		redirect(writer, page)
	})
	mux.HandleFunc("GET "+CallbackPath, func(writer http.ResponseWriter, request *http.Request) {
		var page string
		var err error
		if guestReads {
			page, err = visitors.FinishYandex(request.Context(), request.URL.Query())
		} else if onlyOwner {
			page, err = visitors.FinishOwnerOnly(request.Context(), request.URL.Query())
		} else {
			page, err = visitors.Finish(request.Context(), request.URL.Query())
		}
		if err != nil {
			log.Printf("sign-in: %v", err)
		}
		redirect(writer, page)
	})
	mux.HandleFunc("POST /v1/auth/session", func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		var body struct{ Ticket, Verifier string }
		if err := json.NewDecoder(http.MaxBytesReader(writer, request.Body, 4<<10)).Decode(&body); err != nil {
			writeError(writer, http.StatusBadRequest, "Expected JSON with a ticket and a verifier")
			return
		}
		var session string
		var err error
		if guestReads {
			session, err = visitors.ExchangeYandex(body.Ticket, body.Verifier)
		} else if onlyOwner {
			session, err = visitors.ExchangeOwnerOnly(body.Ticket, body.Verifier)
		} else {
			session, err = visitors.Exchange(body.Ticket, body.Verifier)
		}
		if err != nil {
			writeError(writer, http.StatusForbidden, "The ticket is not valid")
			return
		}
		writeJSON(writer, http.StatusOK, map[string]string{"session": session})
	})
	mux.HandleFunc("OPTIONS /v1/auth/session", preflight("POST, OPTIONS"))
}

func redirect(writer http.ResponseWriter, page string) {
	header := writer.Header()
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Location", page)
	writer.WriteHeader(http.StatusFound)
}

// startIllustration lets only signed-in visitors start a drawing, a few a day
// each. The owner has no limits. What is already drawn or being drawn is open to everyone.
func startIllustration(index houseByID, illustrator Illustrator, visitors *auth.Service, locks ...*sync.Mutex) http.HandlerFunc {
	if illustrator == nil || visitors == nil {
		return func(w http.ResponseWriter, r *http.Request) {
			if h, ok := drawnHouse(index, r); ok && h.RequiresLicensedPhoto() {
				writeError(w, http.StatusUnauthorized, "Sign in to draw the house")
				return
			}
			illustration(index, illustrator)(w, r)
		}
	}
	// Two requests at once must not get past the limit of a visitor.
	one := &sync.Mutex{}
	if len(locks) > 0 && locks[0] != nil {
		one = locks[0]
	}
	return func(writer http.ResponseWriter, request *http.Request) {
		house, ok := drawnHouse(index, request)
		if !ok {
			illustration(index, illustrator)(writer, request)
			return
		}
		one.Lock()
		defer one.Unlock()
		token, _ := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
		user, ok := visitors.User(token)
		picture, err := lookDrawing(illustrator, house, isBeta(request))
		if err == nil && picture.Status == pictures.Drawing && ok {
			err = illustrator.Follow(house, user)
		}
		if err == nil && picture.Status == pictures.Absent {
			writer.Header().Set("Cache-Control", "no-store")
			if !ok {
				writeError(writer, http.StatusUnauthorized, "Sign in to draw the house")
				return
			}
			if !explicitPaidAdmission(writer, request) {
				return
			}
			owner := visitors.Owner(token)
			if !owner && !visitors.Allowed(user) {
				writeJSON(writer, http.StatusTooManyRequests, map[string]any{
					"message": map[string]string{"Error": "No more pictures for you today"},
					"limit":   "visitor",
				})
				return
			}
			picture, err = startDrawing(illustrator, house, user, owner, isBeta(request))
			if err == nil && !owner && picture.Status == pictures.Drawing {
				visitors.Count(user)
			}
		}
		writeIllustration(writer, request, house, picture, err)
	}
}
