package httpapi

import (
	"encoding/json"
	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"net/http"
	"strconv"
	"strings"
)

func addCityMap(mux *http.ServeMux, m *citymap.Map, illustrator Illustrator, purposes Purposes, visitors *auth.Service) {
	addOSMEnrichment(mux, m)
	mux.HandleFunc("GET /v1/cities", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]any{"cities": m.Cities()}) })
	mux.HandleFunc("GET /v1/city/houses", func(w http.ResponseWriter, r *http.Request) {
		city := r.URL.Query().Get("city")
		if city != "samui" && !citymap.MetroCity(city) {
			writeError(w, 400, "unsupported city")
			return
		}
		if !m.CityAvailable(city) {
			writeError(w, 404, "city unavailable")
			return
		}
		offset, limit := 0, 20
		var err error
		if r.URL.Query().Has("offset") {
			offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
			if err != nil || offset < 0 {
				writeError(w, 400, "invalid offset")
				return
			}
		}
		if r.URL.Query().Has("limit") {
			limit, err = strconv.Atoi(r.URL.Query().Get("limit"))
			if err != nil || limit < 1 || limit > 100 {
				writeError(w, 400, "invalid limit")
				return
			}
		}
		result, total, next := m.HouseFeed(city, offset, limit)
		for i, h := range result {
			result[i] = describe(illustrator, purposes, h)
		}
		var featured *[]houses.House
		if offset == 0 {
			rows := m.FeaturedHouses(city)
			for i, h := range rows {
				rows[i] = describe(illustrator, purposes, h)
			}
			featured = &rows
		}
		w.Header().Set("Cache-Control", "no-store")
		mapCityAttribution(w, city)
		writeJSON(w, 200, struct {
			FeaturedHouses *[]houses.House `json:"featured_houses,omitempty"`
			Houses         []houses.House  `json:"houses"`
			Total          int             `json:"total"`
			NextOffset     *int            `json:"next_offset,omitempty"`
		}{featured, result, total, next})
	})

	mux.HandleFunc("GET /v1/map/features", func(w http.ResponseWriter, r *http.Request) {
		city := r.URL.Query().Get("city")
		if !citymap.ValidCity(city) {
			writeError(w, 400, "unsupported city")
			return
		}
		if !m.CityAvailable(city) {
			writeError(w, 404, "city unavailable")
			return
		}
		pieces := strings.Split(r.URL.Query().Get("bbox"), ",")
		var b citymap.Bounds
		if len(pieces) != 4 {
			writeError(w, 400, "bbox must be west,south,east,north")
			return
		}
		for i, p := range pieces {
			v, err := strconv.ParseFloat(p, 64)
			if err != nil {
				writeError(w, 400, "invalid bbox")
				return
			}
			b[i] = v
		}
		zoom, err := strconv.Atoi(r.URL.Query().Get("zoom"))
		if err != nil || zoom < 1 || zoom > 22 || !b.Valid() {
			writeError(w, 400, "invalid bbox or zoom")
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		mapCityAttribution(w, city)
		writeCompressedJSON(w, r, 200, m.Features(city, b, zoom))
	})
	mux.HandleFunc("GET /v1/osm/search", func(w http.ResponseWriter, r *http.Request) {
		city := r.URL.Query().Get("city")
		if city != "samui" && city != "bangkok" {
			writeError(w, 400, "unsupported city")
			return
		}
		q := strings.TrimSpace(r.URL.Query().Get("q"))
		if len([]rune(q)) > 120 {
			writeError(w, 400, "invalid q")
			return
		}
		limit := 20
		if r.URL.Query().Has("limit") {
			n, e := strconv.Atoi(r.URL.Query().Get("limit"))
			if e != nil || n < 1 || n > 100 {
				writeError(w, 400, "invalid limit")
				return
			}
			limit = n
		}
		w.Header().Set("Cache-Control", "no-store")
		mapCityAttribution(w, city)
		writeJSON(w, 200, struct {
			Enabled bool                      `json:"enabled"`
			Results []citymap.OSMSearchResult `json:"results"`
		}{m.OSMEnabledForCity(city), m.OSMSearch(city, q, limit)})
	})
	mux.HandleFunc("OPTIONS /v1/osm/search", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("POST /v1/feature/{id}/photo", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		city, id := r.URL.Query().Get("city"), r.PathValue("id")
		if !citymap.ValidCity(city) {
			writeError(w, 400, "unsupported city")
			return
		}
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || visitors == nil {
			writeError(w, 401, "sign in to search photos")
			return
		}
		user, ok := visitors.User(token)
		if !ok {
			writeError(w, 401, "sign in to search photos")
			return
		}
		if !visitors.Owner(token) {
			writeError(w, http.StatusForbidden, "owner required to add photos")
			return
		}
		if r.Header.Get(paidIntentHeader) != explicitPaidIntent {
			writeError(w, http.StatusPreconditionRequired, "explicit owner photo action required")
			return
		}
		var d citymap.Detail
		var status int
		var err error
		switch r.URL.Query().Get("discovery") {
		case "":
			d, status, err = m.StartPhoto(city, id, user, visitors.Owner(token))
		case "yandex":
			if r.URL.Query().Get("night") == "1" {
				d, status, err = m.StartNightPhoto(city, id, user, visitors.Owner(token))
			} else {
				d, status, err = m.StartYandexPhoto(city, id, user, visitors.Owner(token))
			}
		default:
			writeError(w, 400, "unsupported photo discovery")
			return
		}
		if err != nil {
			writeError(w, 500, "photo search unavailable")
			return
		}
		if status == 404 {
			writeError(w, 404, "feature not found")
			return
		}
		if h, ok := d.House.(houses.House); ok {
			if candidate, yes := m.ApproximateCandidate(d); yes {
				h = candidate
			}
			if ownerSessionStatus(visitors, r) == http.StatusOK {
				h.PhotoReference = m.OwnerPhotoReference(d, h)
			}
			d.House = describe(illustrator, purposes, h)
		}
		if status == 202 {
			w.Header().Set("Retry-After", "3")
		}
		mapCityAttribution(w, city)
		writeJSON(w, status, d)
	})
	mux.HandleFunc("OPTIONS /v1/feature/{id}/photo", preflight("POST, OPTIONS"))
	mux.HandleFunc("POST /v1/feature/{id}/purpose", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		city, id := r.URL.Query().Get("city"), r.PathValue("id")
		if !citymap.ValidCity(city) {
			writeError(w, 400, "unsupported city")
			return
		}
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || visitors == nil {
			writeError(w, 401, "sign in to research purpose")
			return
		}
		user, ok := visitors.User(token)
		if !ok {
			writeError(w, 401, "sign in to research purpose")
			return
		}
		d, status, err := m.StartPurpose(city, id, user, visitors.Owner(token))
		if err != nil {
			writeError(w, 500, "purpose search unavailable")
			return
		}
		if status == 404 {
			writeError(w, 404, "feature not found")
			return
		}
		if h, ok := d.House.(houses.House); ok {
			if candidate, yes := m.ApproximateCandidate(d); yes {
				h = candidate
			}
			d.House = describe(illustrator, purposes, h)
		}
		if status == 202 {
			w.Header().Set("Retry-After", "3")
		}
		mapCityAttribution(w, city)
		writeJSON(w, status, d)
	})
	mux.HandleFunc("OPTIONS /v1/feature/{id}/purpose", preflight("POST, OPTIONS"))
	mux.HandleFunc("GET /v1/research/quota", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || visitors == nil {
			writeError(w, 401, "sign in to research")
			return
		}
		user, ok := visitors.User(token)
		if !ok {
			writeError(w, 401, "sign in to research")
			return
		}
		writeJSON(w, 200, m.Quota(user, visitors.Owner(token)))
	})
	mux.HandleFunc("OPTIONS /v1/research/quota", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("GET /v1/research/night", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || visitors == nil {
			writeError(w, 401, "sign in as owner")
			return
		}
		if _, ok := visitors.User(token); !ok {
			writeError(w, 401, "sign in as owner")
			return
		}
		if !visitors.Owner(token) {
			writeError(w, 403, "owner only")
			return
		}
		writeJSON(w, 200, m.NightProgress())
	})
	mux.HandleFunc("OPTIONS /v1/research/night", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("POST /v1/research/night/batch", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !bearer || visitors == nil {
			writeError(w, 401, "sign in as owner")
			return
		}
		user, ok := visitors.User(token)
		if !ok {
			writeError(w, 401, "sign in as owner")
			return
		}
		if !visitors.Owner(token) {
			writeError(w, 403, "owner only")
			return
		}
		var body struct {
			Items []citymap.NightBatchItem `json:"items"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if decoder.Decode(&body) != nil {
			writeError(w, 400, "invalid batch")
			return
		}
		out, status, err := m.StartNightBatch(user, true, body.Items)
		if err != nil {
			writeError(w, 500, "night batch unavailable")
			return
		}
		if status == 202 {
			w.Header().Set("Retry-After", "3")
		}
		writeJSON(w, status, out)
	})
	mux.HandleFunc("OPTIONS /v1/research/night/batch", preflight("POST, OPTIONS"))

	for _, method := range []string{"GET /v1/feature/{id}", "POST /v1/feature/{id}/research"} {
		mux.HandleFunc(method, func(w http.ResponseWriter, r *http.Request) {
			city := r.URL.Query().Get("city")
			if !citymap.ValidCity(city) {
				writeError(w, 400, "unsupported city")
				return
			}
			if !m.CityAvailable(city) {
				writeError(w, 404, "city unavailable")
				return
			}
			id := r.PathValue("id")
			w.Header().Set("Cache-Control", "no-store")
			var detail citymap.Detail
			var ok bool
			if r.Method == http.MethodGet && r.URL.Query().Get("enrichment") == "1" {
				detail, ok = m.EnrichedDetail(city, id)
			} else {
				detail, ok = m.Detail(city, id)
			}
			if !ok {
				writeError(w, 404, "feature not found")
				return
			}
			status := 200
			// Legacy auto_photo=1 is deliberately read-only for everyone.
			// Only an explicit owner action may add a photo.
			owner := false
			if token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer "); bearer && visitors != nil {
				owner = visitors.Owner(token)
			}
			if r.Method == http.MethodPost {
				token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
				if !bearer || visitors == nil {
					writeError(w, 401, "sign in to research")
					return
				}
				user, ok := visitors.User(token)
				if !ok {
					writeError(w, 401, "sign in to research")
					return
				}
				var err error
				owner = visitors.Owner(token)
				if r.URL.Query().Get("night") == "1" {
					if r.URL.Query().Get("algorithm") != "managed" {
						writeError(w, 400, "night experiment requires managed")
						return
					}
					detail, status, err = m.StartNightResearch(city, id, user, owner, r.URL.Query().Get("accuracy"))
				} else {
					detail, status, err = m.StartAlgorithmAccuracy(r.Context(), city, id, user, owner, r.URL.Query().Get("algorithm"), r.URL.Query().Get("accuracy"))
				}
				if err != nil {
					writeError(w, 500, "research unavailable")
					return
				}
				quota := m.Quota(user, owner)
				detail.Quota = &quota
			}
			// Public responses retain published photo and provenance, but
			// cannot advertise owner-only additions.
			if !owner {
				off := false
				if detail.PhotoSearchAvailable != nil {
					detail.PhotoSearchAvailable = &off
				}
				if detail.AutoPhotoAvailable != nil {
					detail.AutoPhotoAvailable = &off
				}
				if detail.YandexPhotoSearchAvailable != nil {
					detail.YandexPhotoSearchAvailable = &off
				}
				if detail.PhotoStatus == "not_tried" && detail.PhotoReason == "" {
					detail.PhotoReason = "owner_photo_required"
				}
			}
			if h, ok := detail.House.(houses.House); ok {
				if candidate, yes := m.ApproximateCandidate(detail); yes {
					h = candidate
				}
				if ownerSessionStatus(visitors, r) == http.StatusOK {
					h.PhotoReference = m.OwnerPhotoReference(detail, h)
				}
				described := describe(illustrator, purposes, h)
				detail.House = described
				detail.BuildingFacts = described.BuildingFacts
			}
			if status == 202 {
				w.Header().Set("Retry-After", "3")
			}
			mapCityAttribution(w, city)
			writeJSON(w, status, detail)
		})
	}
	// The research trace is a separate private view, not public card data.
	// Use the same verified owner session as generation diagnostics.
	for _, pattern := range []string{"GET /v1/feature/{id}/research/traces", "GET /v1/feature/{id}/research/traces/{run_id}"} {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Cache-Control", "no-store")
			token, bearer := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
			if !bearer || visitors == nil {
				writeError(w, 401, "Sign in as the owner")
				return
			}
			if _, ok := visitors.User(token); !ok {
				writeError(w, 401, "Sign in as the owner")
				return
			}
			if !visitors.Owner(token) {
				writeError(w, 403, "Owner access required")
				return
			}
			city, id := r.URL.Query().Get("city"), r.PathValue("id")
			if !citymap.ValidCity(city) {
				writeError(w, 400, "unsupported city")
				return
			}
			if _, ok := m.Feature(city, id); !ok {
				writeError(w, 404, "feature not found")
				return
			}
			if !m.TraceAvailable() {
				writeError(w, 503, "Research trace unavailable")
				return
			}
			if runID := r.PathValue("run_id"); runID != "" {
				if trace, ok := m.TraceDetail(city, id, runID); ok {
					writeJSON(w, 200, trace)
				} else {
					writeError(w, 404, "Research trace not found")
				}
				return
			}
			offset, limit := 0, 10
			var err error
			if r.URL.Query().Has("offset") {
				offset, err = strconv.Atoi(r.URL.Query().Get("offset"))
				if err != nil || offset < 0 {
					writeError(w, 400, "invalid offset")
					return
				}
			}
			if r.URL.Query().Has("limit") {
				limit, err = strconv.Atoi(r.URL.Query().Get("limit"))
				if err != nil || limit < 1 || limit > 100 {
					writeError(w, 400, "invalid limit")
					return
				}
			}
			if page, ok := m.TraceList(city, id, offset, limit); ok {
				writeJSON(w, 200, page)
			} else {
				writeError(w, 404, "feature not found")
			}
		})
	}
	mux.HandleFunc("OPTIONS /v1/feature/{id}/research/traces", preflight("GET, HEAD, OPTIONS"))
	mux.HandleFunc("OPTIONS /v1/feature/{id}/research/traces/{run_id}", preflight("GET, HEAD, OPTIONS"))

	for _, path := range []string{"/v1/cities", "/v1/city/houses", "/v1/map/features", "/v1/feature/{id}", "/v1/feature/{id}/research"} {
		mux.HandleFunc("OPTIONS "+path, preflight("GET, POST, OPTIONS"))
	}
}

func mapAttribution(w http.ResponseWriter) {
	w.Header().Set("X-Data-Attribution", "(c) OpenStreetMap contributors; (c) how-old-is-this.house, 2024; ODbL 1.0")
	w.Header().Set("Access-Control-Expose-Headers", "X-Data-Attribution")
}

func mapCityAttribution(w http.ResponseWriter, city string) {
	if city == citymap.NYCCityID {
		w.Header().Set("X-Data-Attribution", "NYC Open Data: LPC gpmc-yuvp (2026-12-03), OTI 5zhs-2jue (2026-12-29), AddressPoint uf93-f8nk (2026-07-07); filtered Manhattan, matched exact buildings; NYC Open Data Terms of Use")
		w.Header().Set("Access-Control-Expose-Headers", "X-Data-Attribution")
		return
	}
	if city == "bangkok" {
		w.Header().Set("X-Data-Attribution", "(c) OpenStreetMap contributors; ODbL 1.0; landmark sources per fact")
		w.Header().Set("Access-Control-Expose-Headers", "X-Data-Attribution")
		return
	}
	mapAttribution(w)
}
