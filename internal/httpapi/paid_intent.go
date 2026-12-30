package httpapi

import (
	"net/http"
	"time"

	"github.com/steria-team/steria/internal/citymap"
)

const paidIntentHeader = "X-Steria-Intent"
const explicitPaidIntent = "explicit-search"

// One clock hook for deterministic HTTP admission tests. The production
// deadline is the same fixed instant as the durable experiment.
var ordinaryPaidNow = time.Now

func ordinaryPaidPaused() bool { return citymap.OrdinaryPaidPaused(ordinaryPaidNow()) }

func writeOrdinaryPaidPaused(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusTooManyRequests, map[string]any{
		"reason":  "night_experiment_active",
		"message": map[string]string{"Error": "New ordinary paid requests are paused during the night experiment"},
	})
}

// Presence of this intent marker is a client compatibility boundary, not
// authorization. Call only after existing authentication and an Absent Look.
// Never add it to polling, automatic open, or cache/status reads.
func explicitPaidAdmission(w http.ResponseWriter, r *http.Request) bool {
	if ordinaryPaidPaused() {
		writeOrdinaryPaidPaused(w)
		return false
	}
	if r.Header.Get(paidIntentHeader) != explicitPaidIntent {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusPreconditionRequired, map[string]any{
			"reason":  "explicit_intent_required",
			"message": map[string]string{"Error": "Explicit user action required"},
		})
		return false
	}
	return true
}
