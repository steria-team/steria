package httpapi

import "net/http"

// Version is the version of the server. Raise it with every release and keep
// it in step with openapi.yml (checked by a test).
const Version = "0.25.13"

// builtAt is the RFC 3339 time of the build. The Dockerfile sets it with
// -ldflags; it stays empty in a local run.
var builtAt string

type versionInfo struct {
	Version   string `json:"version"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

func version(writer http.ResponseWriter, _ *http.Request) {
	writer.Header().Set("Cache-Control", "no-cache")
	writeJSON(writer, http.StatusOK, versionInfo{Version: Version, UpdatedAt: builtAt})
}
