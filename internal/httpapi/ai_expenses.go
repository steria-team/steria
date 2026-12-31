package httpapi

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/pictures"
)

type aiExpenseReader interface {
	AIExpenses(day string, offset, limit int) (pictures.AIExpenseSummary, bool)
}

func addAIExpenses(mux *http.ServeMux, illustrator Illustrator, visitors *auth.Service) {
	const path = "/v1/admin/ai-expenses"
	mux.HandleFunc("OPTIONS "+path, preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if token == "" || visitors == nil || !visitors.Owner(token) {
			writeError(w, http.StatusForbidden, "owner required")
			return
		}
		day := r.URL.Query().Get("day")
		if day != "" && day != "all" {
			if _, err := time.Parse(time.DateOnly, day); err != nil {
				writeError(w, http.StatusBadRequest, "invalid day")
				return
			}
		}
		offset, limit := 0, 100
		var err error
		if r.URL.Query().Has("offset") {
			offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
			if err != nil || offset < 0 || offset > 100000 {
				writeError(w, http.StatusBadRequest, "invalid offset")
				return
			}
		}
		if r.URL.Query().Has("limit") {
			limit, err = strconv.Atoi(r.URL.Query().Get("limit"))
			if err != nil || limit < 1 || limit > 200 {
				writeError(w, http.StatusBadRequest, "invalid limit")
				return
			}
		}
		reader, ok := illustrator.(aiExpenseReader)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "AI expense journal unavailable")
			return
		}
		result, ok := reader.AIExpenses(day, offset, limit)
		if !ok {
			writeError(w, http.StatusServiceUnavailable, "AI expense journal unavailable")
			return
		}
		writeJSON(w, http.StatusOK, result)
	})
}
