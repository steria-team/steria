package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/steria-team/steria/internal/auth"
	"github.com/steria-team/steria/internal/citymap"
	"github.com/steria-team/steria/internal/houses"
	"github.com/steria-team/steria/internal/mediaaudit"
	"github.com/steria-team/steria/internal/pictures"
)

const inventoryPath = "/v1/admin/media-inventory"
const inventoryLimit = 20
const inventoryBindingLimit = 32
const inventoryLegacyScanMax = 250000

type mediaInventory struct {
	legacy      *houses.Index
	maps        *citymap.Map
	photos      *photoProxy
	drawingDir  string
	publicMedia *publicMedia
}

type inventoryBinding struct {
	HouseID          string `json:"house_id"`
	City             string `json:"city"`
	FeatureID        string `json:"feature_id,omitempty"`
	Association      string `json:"association"`
	Provenance       string `json:"provenance"`
	RightsState      string `json:"rights_state"`
	ManifestMatch    string `json:"manifest_match"`
	SourcePage       string `json:"source_page,omitempty"`
	OriginalURL      string `json:"original_url,omitempty"`
	Author           string `json:"author,omitempty"`
	License          string `json:"license,omitempty"`
	LicenseURL       string `json:"license_url,omitempty"`
	LicenseURLOrigin string `json:"license_url_origin,omitempty"`
	LicenseFormState string `json:"license_form_state,omitempty"`
	ExpectedSHA256   string `json:"expected_sha256,omitempty"`
	OriginalSHA1     string `json:"original_sha1,omitempty"`
	CheckedDate      string `json:"checked_date,omitempty"`
}

type inventoryItem struct {
	MediaID           string             `json:"media_id"`
	Variant           string             `json:"variant"`
	Storage           string             `json:"storage"`
	Bytes             mediaaudit.Bytes   `json:"bytes"`
	Bindings          []inventoryBinding `json:"bindings"`
	PhotoInputs       *int               `json:"photo_inputs,omitempty"`
	PublicSourcePages []string           `json:"public_source_pages,omitempty"`
	MetadataState     string             `json:"metadata_state,omitempty"`
}
type inventoryResponse struct {
	Kind                        string          `json:"kind"`
	Offset                      int             `json:"offset"`
	Limit                       int             `json:"limit"`
	TotalCandidates             int             `json:"total_candidates"`
	NextOffset                  *int            `json:"next_offset,omitempty"`
	SkippedPage                 int             `json:"skipped_page"`
	SkippedReasons              map[string]int  `json:"skipped_reasons"`
	ScanState                   string          `json:"scan_state"`
	ManifestState               string          `json:"manifest_state"`
	ManifestActive              bool            `json:"manifest_active"`
	ManifestActiveMetadataMatch bool            `json:"manifest_active_metadata_match"`
	Items                       []inventoryItem `json:"items"`
}

// Explicit authorization inside the handler is required even when the legacy
// compatibility constructor is used. The public guest allowlist is unchanged.
func addMediaInventory(mux *http.ServeMux, visitors *auth.Service, inv mediaInventory) {
	mux.HandleFunc("GET "+inventoryPath, func(w http.ResponseWriter, r *http.Request) {
		privateOwnerHeaders(w.Header())
		if status := ownerSessionStatus(visitors, r); status != http.StatusOK {
			writeOwnerGateDenied(w, status)
			return
		}
		if queryCredentials(r) || !validPublicQuery(r, publicReadRoute{query: []string{"kind", "offset", "limit"}}) {
			writeError(w, 400, "invalid inventory query")
			return
		}
		q := r.URL.Query()
		kind := q.Get("kind")
		if !containsPublicKey([]string{"memory", "curated", "generated", "manifest"}, kind) {
			writeError(w, 400, "invalid inventory kind")
			return
		}
		offset, limit := 0, 10
		var e error
		if q.Has("offset") {
			offset, e = strconv.Atoi(q.Get("offset"))
			if e != nil || offset < 0 || offset > mediaaudit.MaxScan {
				writeError(w, 400, "invalid offset")
				return
			}
		}
		if q.Has("limit") {
			limit, e = strconv.Atoi(q.Get("limit"))
			if e != nil || limit < 1 || limit > inventoryLimit {
				writeError(w, 400, "invalid limit")
				return
			}
		}
		manifest := readInventoryManifest(os.Getenv("PUBLIC_READ_ONLY_MEDIA_DIR"))
		if manifest.root != nil {
			defer manifest.root.Close()
		}
		out := inventoryResponse{Kind: kind, Offset: offset, Limit: limit, ManifestState: manifest.state, ManifestActive: inv.publicMedia != nil, ManifestActiveMetadataMatch: manifest.matchesLoaded(inv.publicMedia), Items: []inventoryItem{}, ScanState: "complete", SkippedReasons: map[string]int{}}
		switch kind {
		case "memory":
			inv.memory(&out, manifest)
		case "curated":
			inv.curated(&out, manifest)
		case "generated":
			inv.generated(&out, manifest)
		case "manifest":
			inv.manifest(&out, manifest)
		}
		writePublicJSON(w, r, http.StatusOK, out)
	})
	mux.HandleFunc("OPTIONS "+inventoryPath, preflight("GET, HEAD, OPTIONS"))
}

func inventorySkip(out *inventoryResponse, reason string) {
	out.SkippedPage++
	if out.SkippedReasons == nil {
		out.SkippedReasons = map[string]int{}
	}
	out.SkippedReasons[reason]++
}
func inventoryPage(out *inventoryResponse, total int) (int, int) {
	out.TotalCandidates = total
	start := min(out.Offset, total)
	end := min(start+out.Limit, total)
	if end < total {
		out.NextOffset = &end
	}
	return start, end
}
func inventoryOriginal(raw string) string {
	if !strings.HasPrefix(raw, "https://upload.wikimedia.org/wikipedia/commons/") {
		return ""
	}
	return publicCitation(raw)
}
func inventoryLicenseLink(label, stored string) (string, string) {
	if safe := publicCitation(stored); safe != "" {
		return safe, "stored"
	}
	candidate := ""
	switch label {
	case "CC0":
		candidate = "https://creativecommons.org/publicdomain/zero/1.0/"
	case "Public domain":
		candidate = "https://creativecommons.org/publicdomain/mark/1.0/"
	default:
		parts := strings.Fields(label)
		if len(parts) == 3 {
			candidate = "https://creativecommons.org/licenses/" + strings.ToLower(parts[1]) + "/" + parts[2] + "/"
		}
	}
	if publicPhotoLicense(label, candidate) {
		return candidate, "derived_from_label"
	}
	return "", ""
}

// A syntactically equivalent trailing slash is an audit finding, not a
// modification to the reviewed public rights gate or an approval.
func inventoryLicenseForm(label, stored string) string {
	if stored == "" {
		return "stored_url_missing"
	}
	if publicPhotoLicense(label, stored) {
		return "canonical_supported"
	}
	if !strings.HasSuffix(stored, "/") && publicPhotoLicense(label, stored+"/") {
		return "canonical_equivalent_unaccepted"
	}
	return "unsupported_or_unconfirmed"
}
func inventoryHash(raw string, n int) string {
	if len(raw) != n {
		return ""
	}
	for _, c := range raw {
		if !strings.ContainsRune("0123456789abcdef", c) {
			return ""
		}
	}
	return raw
}
func inventoryBindingOf(h houses.House, provenance, association, variant, id string, b mediaaudit.Bytes, m inventoryManifest) inventoryBinding {
	city := h.CityID
	if city == "" {
		city = "spb"
	}
	out := inventoryBinding{HouseID: h.ID(), City: city, FeatureID: publicText(h.FeatureID, 120), Association: association, Provenance: provenance, RightsState: "unreviewed_generated"}
	if p := h.Photo; p != nil && variant == "photo" {
		out.RightsState = "metadata_only_unapproved"
		if publicCommonsPage(p.Page) {
			out.SourcePage = p.Page
		}
		out.OriginalURL = inventoryOriginal(p.OriginalURL)
		out.Author = publicText(p.Author, 200)
		out.License = publicText(p.License, 80)
		out.LicenseURL, out.LicenseURLOrigin = inventoryLicenseLink(p.License, p.LicenseURL)
		out.LicenseFormState = inventoryLicenseForm(p.License, p.LicenseURL)
		out.ExpectedSHA256 = inventoryHash(p.SourceSHA256, 64)
		out.OriginalSHA1 = inventoryHash(p.SourceSHA1, 40)
		out.CheckedDate = publicDay(p.CheckedAt)
	}
	out.ManifestMatch = m.match(variant, id, h, b)
	if out.ManifestMatch == "metadata_and_bytes_match" {
		out.RightsState = "matching_approval_record_not_activation"
	}
	return out
}

// Snapshot only immutable cached bodies; never call proxy.get, touch LRU,
// wait for inflight work, or follow an upstream source.
type memoryInventoryFile struct {
	key  string
	file *photoFile
}

func (inv mediaInventory) memory(out *inventoryResponse, manifest inventoryManifest) {
	if inv.photos == nil {
		out.ScanState = "unavailable"
		return
	}
	inv.photos.mutex.Lock()
	if len(inv.photos.files) > mediaaudit.MaxScan {
		inv.photos.mutex.Unlock()
		out.ScanState = "scan_limit"
		return
	}
	rows := make([]memoryInventoryFile, 0, len(inv.photos.files))
	for k, e := range inv.photos.files {
		if e != nil {
			if f, ok := e.Value.(*photoFile); ok && f != nil {
				rows = append(rows, memoryInventoryFile{k, f})
			}
		}
	}
	inv.photos.mutex.Unlock()
	sort.Slice(rows, func(i, j int) bool { return rows[i].key < rows[j].key })
	start, end := inventoryPage(out, len(rows))
	// Build reverse bindings once for the selected cache page only.
	wanted := map[string]bool{}
	for _, row := range rows[start:end] {
		if legacyShareID.MatchString(row.key) {
			wanted[row.key] = true
		}
	}
	legacy := map[string][]houses.House{}
	if len(wanted) > 0 {
		var ok bool
		legacy, ok = inv.legacy.InventoryPhotoHouses(wanted, inventoryLegacyScanMax, inventoryBindingLimit)
		if !ok {
			out.ScanState = "legacy_bindings_unavailable"
		}
	}

	for _, row := range rows[start:end] {
		id, _, _ := strings.Cut(row.key, "|")
		if !publicMediaID.MatchString(id) || row.file.id != row.key {
			inventorySkip(out, "invalid_cache_identity")
			continue
		}
		bytes := mediaaudit.Memory(row.file.body, row.file.contentType)
		item := inventoryItem{MediaID: id, Variant: "photo", Storage: "memory", Bytes: bytes, Bindings: []inventoryBinding{}}
		if legacyShareID.MatchString(id) {
			bindings, ok := inventoryLegacyPhotoBindings(legacy[id], row.key, bytes, manifest)
			if !ok {
				inventorySkip(out, "binding_limit")
				continue
			}
			item.Bindings = bindings
		} else if inv.maps != nil {
			for _, ref := range inv.maps.InventoryPhotoBindings(id) {
				if ref.House.Photo != nil && photoCacheKey(ref.House.Photo) == row.key {
					p := ref.House.Photo
					if bytes.State == "present" && (p.SourceSHA256 != "" && p.SourceSHA256 != bytes.SHA256 || p.SourceBytes > 0 && int64(p.SourceBytes) != bytes.Size) {
						bytes.State = "reviewed_hash_mismatch"
						item.Bytes = bytes
					}
					item.Bindings = append(item.Bindings, inventoryBindingOf(ref.House, ref.Provenance, ref.Association, item.Variant, id, bytes, manifest))
				}
			}
		}
		if len(item.Bindings) == 0 {
			inventorySkip(out, "cache_binding_unresolved")
			continue
		}
		out.Items = append(out.Items, item)
	}
}

// Reject an over-shared image instead of returning a misleading truncated
// association. The caller provides only selected canonical compiled rows.
func inventoryLegacyPhotoBindings(rows []houses.House, key string, b mediaaudit.Bytes, manifest inventoryManifest) ([]inventoryBinding, bool) {
	if len(rows) > inventoryBindingLimit {
		return nil, false
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].ID() < rows[j].ID() })
	out := []inventoryBinding{}
	for _, h := range rows {
		if h.Photo != nil && photoCacheKey(h.Photo) == key {
			out = append(out, inventoryBindingOf(h, "legacy_catalog_automatic", "exact_catalog_id", "photo", key, b, manifest))
		}
	}
	return out, true
}

func (inv mediaInventory) curated(out *inventoryResponse, manifest inventoryManifest) {
	if inv.maps == nil {
		out.ScanState = "unavailable"
		return
	}
	ids := inv.maps.InventoryCuratedIDs()
	if len(ids) == 0 {
		out.ScanState = "curated_references_unavailable"
		return
	}
	sort.Strings(ids)
	start, end := inventoryPage(out, len(ids))
	var root *os.Root
	if inv.photos != nil && inv.photos.curatedDir != "" {
		root, _ = os.OpenRoot(inv.photos.curatedDir)
		if root != nil {
			defer root.Close()
		}
	}
	if root == nil {
		out.ScanState = "cache_unavailable"
	}
	for _, id := range ids[start:end] {
		found := false
		for _, ref := range inv.maps.InventoryPhotoBindings(id) {
			if ref.Provenance != "curated_reviewed_reference" || ref.House.Photo == nil {
				continue
			}
			p := ref.House.Photo
			digest := inventoryHash(p.SourceSHA256, 64)
			if digest == "" {
				continue
			}
			b := mediaaudit.File(root, digest+".jpg")
			if b.State == "present" && (b.SHA256 != digest || b.Size != int64(p.SourceBytes) || b.ContentType != "image/jpeg") {
				b.State = "reviewed_hash_mismatch"
			}
			out.Items = append(out.Items, inventoryItem{MediaID: id, Variant: "photo", Storage: "curated_disk", Bytes: b, Bindings: []inventoryBinding{inventoryBindingOf(ref.House, ref.Provenance, ref.Association, "photo", id, b, manifest)}})
			found = true
		}
		if !found {
			inventorySkip(out, "curated_binding_unresolved")
		}
	}
}

func parseInventoryDrawing(name string) (string, string, bool) {
	for _, v := range []struct{ suffix, kind string }{{".beta.v" + pictures.BetaEdition + ".jpg", "beta"}, {".approx.v" + pictures.ApproximateEdition + ".jpg", "approximate"}, {".v" + pictures.Edition + ".jpg", "classic"}} {
		if id, ok := strings.CutSuffix(name, v.suffix); ok && publicMediaID.MatchString(id) {
			return id, v.kind, true
		}
	}
	return "", "", false
}

type inventoryDrawingMetadata struct {
	Address            *string `json:"address"`
	Approximate        bool    `json:"approximate"`
	ApproximateCity    string  `json:"approximate_city"`
	ApproximateFeature string  `json:"approximate_feature"`
	NightReserved      bool    `json:"night_reserved"`
	GeometryCanary     bool    `json:"geometry_canary"`
	Facts              *struct {
		Photos  *int     `json:"photos"`
		Sources []string `json:"sources"`
	} `json:"facts"`
}

// Only selected safe typed metadata fields of an existing drawing record;
// do not return record content, prompt, description, trace or private path.
func readInventoryDrawingMetadata(root *os.Root, name string) (inventoryDrawingMetadata, string) {
	var m *inventoryDrawingMetadata
	record := strings.TrimSuffix(name, ".jpg") + ".json"
	info, e := root.Lstat(record)
	if os.IsNotExist(e) {
		return inventoryDrawingMetadata{}, "missing"
	}
	if e != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > 64<<10 {
		return inventoryDrawingMetadata{}, "unavailable"
	}
	f, e := mediaaudit.OpenChild(root, record)
	if e != nil {
		return inventoryDrawingMetadata{}, "unavailable"
	}
	defer f.Close()
	current, e := f.Stat()
	if e != nil || !current.Mode().IsRegular() || !os.SameFile(info, current) || current.Size() != info.Size() || !current.ModTime().Equal(info.ModTime()) {
		return inventoryDrawingMetadata{}, "unavailable"
	}
	b, e := io.ReadAll(io.LimitReader(f, (64<<10)+1))
	after, statErr := root.Lstat(record)
	if e != nil || statErr != nil || !after.Mode().IsRegular() || !os.SameFile(info, after) || !after.ModTime().Equal(info.ModTime()) || after.Size() != info.Size() || int64(len(b)) != info.Size() || json.Unmarshal(b, &m) != nil || m == nil || m.Address == nil || m.Facts == nil {
		return inventoryDrawingMetadata{}, "unavailable"
	}
	return *m, "present"
}

func (inv mediaInventory) generated(out *inventoryResponse, manifest inventoryManifest) {
	if inv.drawingDir == "" {
		out.ScanState = "unavailable"
		return
	}
	root, e := os.OpenRoot(inv.drawingDir)
	if e != nil {
		out.ScanState = "unavailable"
		return
	}
	defer root.Close()
	entries, state := mediaaudit.Directory(root)
	if state != "complete" {
		out.ScanState = state
		return
	}
	names := []string{}
	for _, entry := range entries {
		if _, _, ok := parseInventoryDrawing(entry.Name()); ok {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	start, end := inventoryPage(out, len(names))
	for _, name := range names[start:end] {
		id, variant, _ := parseInventoryDrawing(name)
		meta, metaState := readInventoryDrawingMetadata(root, name)
		if metaState != "present" {
			inventorySkip(out, "generated_provenance_unavailable")
			continue
		}
		if meta.NightReserved || meta.GeometryCanary {
			inventorySkip(out, "excluded_experiment")
			continue
		}
		var h houses.House
		var exact bool
		declared := meta.ApproximateCity != "" || meta.ApproximateFeature != ""
		if meta.Approximate != (variant == "approximate") || declared != (variant == "approximate") || declared && (meta.ApproximateCity == "" || meta.ApproximateFeature == "") {
			inventorySkip(out, "generated_binding_unresolved")
			continue
		}
		if legacyShareID.MatchString(id) {
			if inv.legacy != nil && (!declared || meta.ApproximateCity == "spb" && meta.ApproximateFeature == id) {
				h, exact = inv.legacy.ByID(id)
			}
		} else if inv.maps != nil {
			if declared {
				h, exact = inv.maps.InventoryFeatureIdentity(meta.ApproximateCity, meta.ApproximateFeature, id)
			} else {
				h, exact = inv.maps.InventoryKnownHouse(id)
			}
		}
		legacy := legacyShareID.MatchString(id)
		if !exact || h.ID() != id || legacy && *meta.Address != h.Address || !legacy && !declared && h.Address != "" && *meta.Address != "" && *meta.Address != h.Address {
			inventorySkip(out, "generated_binding_unresolved")
			continue
		}
		association := "exact_catalog_id"
		if !legacy && !declared {
			// Old map records lack the declared feature ID; the filename and
			// stored index are a reference, not a current exact visual proof.
			association = "stored_binding_current_unresolved"
		}
		b := mediaaudit.File(root, name)
		if b.State == "present" && b.ContentType != "image/jpeg" {
			b.State = "invalid_type"
			b.SHA256 = ""
		}
		item := inventoryItem{MediaID: id, Variant: variant, Storage: "generated_disk", Bytes: b, MetadataState: metaState, Bindings: []inventoryBinding{inventoryBindingOf(h, "generated_existing_file", association, variant, id, b, manifest)}}
		if meta.Facts.Photos != nil && *meta.Facts.Photos >= 0 && *meta.Facts.Photos <= 100 {
			item.PhotoInputs = meta.Facts.Photos
		}
		// Source pages are evidence only, never proof of derivative rights.
		for _, raw := range meta.Facts.Sources {
			if publicCommonsPage(raw) && len(item.PublicSourcePages) < 8 {
				item.PublicSourcePages = append(item.PublicSourcePages, raw)
			}
		}
		out.Items = append(out.Items, item)
	}
}

func (inv mediaInventory) manifest(out *inventoryResponse, m inventoryManifest) {
	if m.state != "metadata_valid" {
		out.ScanState = m.state
		return
	}
	start, end := inventoryPage(out, len(m.records))
	for _, rec := range m.records[start:end] {
		b := mediaaudit.File(m.root, rec.localName())
		if b.State == "present" && (b.SHA256 != rec.SHA256 || b.Size != rec.Bytes || b.ContentType != rec.ContentType) {
			b.State = "approved_hash_mismatch"
		}
		var h houses.House
		var exact bool
		association := "exact_catalog_id"
		if rec.City == "spb" && inv.legacy != nil {
			h, exact = inv.legacy.ByID(rec.HouseID)
		} else if inv.maps != nil {
			if rec.Variant != "photo" {
				h, exact = inv.maps.InventoryFeatureIdentity(rec.City, rec.FeatureID, rec.HouseID)
			} else {
				for _, ref := range inv.maps.InventoryPhotoBindings(rec.ID) {
					if publicMediaMatchesHouse(rec, ref.House) {
						h, exact = ref.House, true
						association = ref.Association
						break
					}
				}
			}
		}
		if !exact || !publicMediaMatchesHouse(rec, h) {
			// The configured manifest itself has bounded validated metadata.
			// Show rejected association with controlled reason, not a claim
			// that the current catalog authorizes the file.
			reason := "current_binding_unresolved"
			if exact {
				reason = "binding_or_credit_mismatch"
			}
			binding := inventoryBinding{HouseID: rec.HouseID, City: rec.City, FeatureID: rec.FeatureID, Association: "unresolved", Provenance: "approval_record_metadata", RightsState: "approval_not_confirmed", ManifestMatch: reason, SourcePage: rec.SourcePage, Author: rec.Author, License: rec.License, LicenseURL: rec.LicenseURL, LicenseURLOrigin: "manifest_record", ExpectedSHA256: rec.SHA256}
			out.Items = append(out.Items, inventoryItem{MediaID: rec.ID, Variant: rec.Variant, Storage: "manifest_disk", Bytes: b, Bindings: []inventoryBinding{binding}})
			continue
		}
		out.Items = append(out.Items, inventoryItem{MediaID: rec.ID, Variant: rec.Variant, Storage: "manifest_disk", Bytes: b, Bindings: []inventoryBinding{inventoryBindingOf(h, "approved_record_metadata", association, rec.Variant, rec.ID, b, m)}})
	}
}
