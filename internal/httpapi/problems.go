package httpapi

import (
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/pictures"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type problemReader interface {
	Problems(pictures.ProblemFilter) pictures.ProblemPage
}

func illustrationProblems(illustrator Illustrator, visitors *auth.Service) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(request.Header.Get("Authorization"), "Bearer ")
		if !bearer || visitors == nil {
			writeError(writer, http.StatusUnauthorized, "Sign in as the owner")
			return
		}
		if _, ok := visitors.User(token); !ok {
			writeError(writer, http.StatusUnauthorized, "Sign in as the owner")
			return
		}
		if !visitors.Owner(token) {
			writeError(writer, http.StatusForbidden, "Owner access required")
			return
		}
		reader, ok := illustrator.(problemReader)
		if !ok {
			writeError(writer, http.StatusNotFound, "Generation problems unavailable")
			return
		}
		q := request.URL.Query()
		filter := pictures.ProblemFilter{Algorithm: q.Get("algorithm"), Status: q.Get("status"), Limit: 50}
		if filter.Algorithm != "" && filter.Algorithm != "classic" && filter.Algorithm != "beta" && filter.Algorithm != "approximate" && filter.Algorithm != "geometry_canary" ||
			filter.Status != "" && filter.Status != "recovered" && filter.Status != "failed" && filter.Status != "unknown" {
			writeError(writer, http.StatusBadRequest, "Invalid algorithm or status")
			return
		}
		var err error
		if q.Has("from") {
			filter.From, err = time.Parse(time.RFC3339, q.Get("from"))
			if err != nil {
				writeError(writer, http.StatusBadRequest, "Invalid from")
				return
			}
		}
		if q.Has("limit") {
			filter.Limit, err = strconv.Atoi(q.Get("limit"))
			if err != nil || filter.Limit < 1 || filter.Limit > 100 {
				writeError(writer, http.StatusBadRequest, "Invalid limit")
				return
			}
		}
		if q.Has("offset") {
			filter.Offset, err = strconv.Atoi(q.Get("offset"))
			if err != nil || filter.Offset < 0 {
				writeError(writer, http.StatusBadRequest, "Invalid offset")
				return
			}
		}
		writeJSON(writer, http.StatusOK, reader.Problems(filter))
	}
}
