package httpapi

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

type webhookRequest struct {
	Session     string `json:"session"`
	QueryResult struct {
		Intent *struct {
			DisplayName string `json:"displayName"`
		} `json:"intent"`
		Messages json.RawMessage `json:"fulfillmentMessages"`
	} `json:"queryResult"`
}

func dialogflow(writer http.ResponseWriter, request *http.Request) {
	body, err := io.ReadAll(http.MaxBytesReader(writer, request.Body, 1<<20))
	var tooLarge *http.MaxBytesError
	if errors.As(err, &tooLarge) {
		writeJSON(writer, http.StatusRequestEntityTooLarge, map[string]string{"message": "Request too large"})
		return
	}
	var input webhookRequest
	if err != nil || json.Unmarshal(body, &input) != nil {
		writeJSON(writer, http.StatusBadRequest, map[string]string{"message": "Invalid JSON"})
		return
	}

	if input.QueryResult.Intent == nil {
		if input.Session == "" {
			writeJSON(writer, http.StatusBadRequest, map[string]string{"message": "Missing queryResult.intent"})
			return
		}
		parameters := map[string]string{"error_type": "InvalidRequest", "error_text": "Missing queryResult.intent"}
		writeJSON(writer, http.StatusOK, map[string]any{
			"followupEventInput": errorEvent(parameters),
			"outputContexts": []any{map[string]any{
				"name":          input.Session + "/contexts/ErrorData",
				"lifespanCount": 5,
				"parameters":    parameters,
			}},
		})
		return
	}
	switch input.QueryResult.Intent.DisplayName {
	case "Version":
		writeJSON(writer, http.StatusOK, textResponse(Version))
	case "ErrorHelp":
		writeJSON(writer, http.StatusOK, map[string]any{
			"fulfillmentMessages": input.QueryResult.Messages,
			"followupEventInput":  errorEvent(map[string]string{"error_type": "TestError", "error_text": ""}),
		})
	default:
		writeJSON(writer, http.StatusOK, textResponse("testing 4.0"))
	}
}

func errorEvent(parameters map[string]string) map[string]any {
	return map[string]any{
		"name":         "event_error",
		"languageCode": "en-US",
		"parameters":   parameters,
	}
}

func textResponse(text string) map[string]any {
	return map[string]any{
		"fulfillmentMessages": []any{map[string]any{
			"text": map[string]any{"text": []string{text}},
		}},
	}
}
