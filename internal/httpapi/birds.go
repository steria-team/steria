package httpapi

import (
	"net/http"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/birds"
)

// WithBirds keeps a separate mandatory owner gate around the private eBird
// projection, including in the building API's emergency compatibility mode.
func WithBirds(next http.Handler, visitors *auth.Service, service *birds.Service) http.Handler {
	gated := ownerOnlyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		status, body := service.Handle(r)
		if status != 200 {
			writeError(w, status, http.StatusText(status))
			return
		}
		writeCompressedJSON(w, r, status, body)
	}), visitors)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/v1/birds/") {
			gated.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}
