package httpapi

import (
	"net/http"

	"github.com/steria-team/steria/internal/houses"
)

func architect(index *houses.Index, illustrator Illustrator, purposes Purposes) http.HandlerFunc {
	return func(writer http.ResponseWriter, request *http.Request) {
		name := request.URL.Query().Get("name")
		if name == "" {
			writeError(writer, http.StatusBadRequest, "name is required")
			return
		}
		works := index.Works(name)
		if len(works) == 0 {
			writeError(writer, http.StatusNotFound, "No houses of this architect: "+name)
			return
		}
		for i := range works {
			works[i] = describe(illustrator, purposes, works[i])
		}
		attribute(writer)
		writeJSON(writer, http.StatusOK, map[string]any{"works": works})
	}
}
