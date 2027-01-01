package httpapi

import (
	"net/http"
	"strconv"

	"github.com/steria-team/steria/internal/houses"
)

// Immutable early seven from the existing SPB homepage curation in
// steria-ui/lib/data/featured_houses.dart (04947f3c). These are only exact
// legacy identities, not copied facts, coordinates, photos or AI results.
// Data below comes solely from the current immutable compiled index.
var publicSPBCuratedIDs = [...]string{
	"46c21a0ced64be76", // Исаакиевский собор
	"7fd8c1b7e10cc830", // Дом Зингера
	"6e75632ccf52d10a", // Кунсткамера
	"3687ee9f01feb47a", // Спас на Крови
	"ea9997a76d5d3f25", // Соборная мечеть
	"7c336ebedd2670a4", // Елисеевский магазин
	"c8fb799958d5ecab", // Михайловский замок
}

type publicSPBFeedHouse struct {
	publicHouseDTO
	LegacyID string `json:"legacy_id"`
}
type publicSPBFeedDTO struct {
	Houses     []publicSPBFeedHouse `json:"houses"`
	Total      int                  `json:"total"`
	NextOffset *int                 `json:"next_offset,omitempty"`
}

// Guest-only entry. Validate all seven exact identities before serving pages,
// so a changed or missing catalog cannot pretend to be an empty ready feed.
// No legacy purposes.Look, map enrichment, illustration/provider lookup, or
// mutation. Existing locally approved photo metadata can survive the shared
// public projection; no bundled image or public rights inference.
func servePublicSPBFeed(w http.ResponseWriter, r *http.Request, index *houses.Index, media *publicMedia) {
	q := r.URL.Query()
	offset, limit := 0, 6
	var err error
	if q.Has("offset") {
		offset, err = strconv.Atoi(q.Get("offset"))
		if err != nil || offset < 0 {
			writePublicJSON(w, r, 400, map[string]string{"message": "invalid offset"})
			return
		}
	}
	if q.Has("limit") {
		limit, err = strconv.Atoi(q.Get("limit"))
		if err != nil || limit < 1 || limit > 100 {
			writePublicJSON(w, r, 400, map[string]string{"message": "invalid limit"})
			return
		}
	}
	if index == nil {
		writePublicJSON(w, r, 503, map[string]string{"message": "public catalog unavailable"})
		return
	}
	rows := make([]publicSPBFeedHouse, 0, len(publicSPBCuratedIDs))
	for _, id := range publicSPBCuratedIDs {
		h, ok := index.ByID(id)
		if !ok || h.ID() != id || h.Address == "" || h.CityID != "" && h.CityID != "spb" {
			writePublicJSON(w, r, 503, map[string]string{"message": "public catalog unavailable"})
			return
		}
		// Legacy baseline named-purpose inference is local and independent of
		// cached AI results. Canonical facts retain established provenance.
		h.Purpose = h.KnownPurpose()
		h.BuildingFacts = houses.LegacyBuildingFacts(h)
		h.CityID = "spb"
		rows = append(rows, publicSPBFeedHouse{publicHouseOf(h, media), id})
	}
	total := len(rows)
	offset = min(offset, total)
	end := min(offset+limit, total)
	out := publicSPBFeedDTO{Houses: rows[offset:end], Total: total}
	if end < total {
		out.NextOffset = &end
	}
	attribute(w)
	writePublicJSON(w, r, http.StatusOK, out)
}
