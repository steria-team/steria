package httpapi

import (
	"os"
	"strings"
	"testing"
)

func TestVersion(test *testing.T) {
	handler := New(nil, nil, nil, nil, "", nil)
	checkJSON(test, request(handler, "GET", "/v1/version", ""), 200, `{"version":"`+Version+`"}`)

	builtAt = "2026-12-30T08:00:00Z"
	defer func() { builtAt = "" }()
	checkJSON(test, request(handler, "GET", "/v1/version", ""), 200,
		`{"version":"`+Version+`","updated_at":"2026-12-30T08:00:00Z"}`)
}

func TestVersionMatchesOpenAPI(test *testing.T) {
	spec, err := os.ReadFile("../../openapi.yml")
	if err != nil {
		test.Fatal(err)
	}
	if !strings.Contains(string(spec), "\n  version: "+Version+"\n") {
		test.Errorf("openapi.yml does not have version %s", Version)
	}
}
