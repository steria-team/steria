package httpapi

import (
	"compress/gzip"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"sync"
)

var gzipWriters = sync.Pool{New: func() any {
	w, _ := gzip.NewWriterLevel(nil, gzip.BestSpeed)
	return w
}}

// writeCompressedJSON is writeJSON for large answers, such as the outlines of
// the map: coordinates shrink about five times.
func writeCompressedJSON(writer http.ResponseWriter, request *http.Request, status int, payload any) {
	writer.Header().Add("Vary", "Accept-Encoding")
	if !acceptsGzip(request.Header.Get("Accept-Encoding")) {
		writeJSON(writer, status, payload)
		return
	}
	writer.Header().Set("Content-Type", "application/json; charset=utf-8")
	writer.Header().Set("Content-Encoding", "gzip")
	writer.WriteHeader(status)
	if request.Method == http.MethodHead {
		return
	}
	compressed := gzipWriters.Get().(*gzip.Writer)
	defer gzipWriters.Put(compressed)
	compressed.Reset(writer)
	json.NewEncoder(compressed).Encode(payload)
	compressed.Close()
}

func acceptsGzip(header string) bool {
	for _, item := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(item), ";")
		if !strings.EqualFold(strings.TrimSpace(name), "gzip") {
			continue
		}
		quality, found := strings.CutPrefix(strings.TrimSpace(params), "q=")
		if !found {
			return true
		}
		value, err := strconv.ParseFloat(quality, 64)
		return err == nil && value > 0
	}
	return false
}
