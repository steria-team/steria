package citymap

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

const mskPhotoCandidateSHA = "3ff23d0b98b5a373f4314a7199e06d4b1f66798578f33f5bdf41d16844bc6bc7"

type mskPhotoCandidate struct {
	Title       string  `json:"file_title"`
	SourceFID   int64   `json:"source_fid"`
	Match       string  `json:"match"`
	IoU         float64 `json:"iou"`
	Eligibility string  `json:"eligibility"`
}
type mskPhotoCandidates struct {
	Version          int
	City, Source     string
	SourceURL        string `json:"source_url"`
	DatasetSnapshot  string `json:"dataset_snapshot"`
	DatasetSHA256    string `json:"dataset_sha256"`
	CrosswalkSHA256  string `json:"crosswalk_sha256"`
	FootprintsSHA256 string `json:"footprints_sha256"`
	DataLicense      string `json:"data_license"`
	PhotoRights      string `json:"photo_rights"`
	Verified         bool
	Records          map[string]mskPhotoCandidate
}

var mskCandidateID = regexp.MustCompile(`^msk-osm-(way|relation)-[1-9][0-9]*$`)
var mskCandidateFileExt = regexp.MustCompile(`(?i)\.(jpe?g|png|tiff?|webp)$`)

func validMskCandidateTitle(title string) bool {
	name, ok := strings.CutPrefix(title, "File:")
	return ok && len(name) > 0 && len(name) <= 240 && mskCandidateFileExt.MatchString(name) &&
		!strings.ContainsAny(name, `/\%:;|#?[]{}<>`) &&
		!strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || unicode.In(r, unicode.Cf) })
}

// Optional local discovery index; exact immutable artifact and pack digest.
// Never fetch external URLs at startup and never expose raw pointer URLs.
func loadMskPhotoCandidates(dir string, manifest packManifest) (map[string]mskPhotoCandidate, error) {
	f, e := os.Open(filepath.Join(dir, "msk-hoith-photo-candidates.json"))
	if e != nil {
		return nil, e
	}
	defer f.Close()
	b, e := io.ReadAll(io.LimitReader(f, (1<<20)+1))
	if e != nil || len(b) > 1<<20 {
		return nil, errors.New("invalid photo candidate size")
	}
	sum := sha256.Sum256(b)
	if hex.EncodeToString(sum[:]) != mskPhotoCandidateSHA {
		return nil, errors.New("invalid photo candidate snapshot hash")
	}
	var sc mskPhotoCandidates
	if json.Unmarshal(b, &sc) != nil || sc.Version != 1 || sc.City != "msk" || sc.Source != "how-old-is-this.house" ||
		sc.SourceURL != "https://kontikimaps.ru/how-old/cities250/datasets/" || sc.DatasetSnapshot != "2023-11-18" ||
		sc.DatasetSHA256 != "460eb74f35bb9be43ad095ca61738fd3402fad976949639e94563839e91f0fc8" ||
		sc.CrosswalkSHA256 != "4145c0d2d9f0826af7b9ef227021b09734252e313a3032027f52207feee0c7c7" ||
		sc.FootprintsSHA256 != manifest.FootprintsSHA256 || manifest.City != "msk" ||
		sc.DataLicense != "ODbL-1.0" || sc.PhotoRights != "unverified" || sc.Verified || len(sc.Records) != 690 {
		return nil, errors.New("invalid photo candidate metadata")
	}
	seen := map[string]bool{}
	for id, c := range sc.Records {
		title := strings.ReplaceAll(c.Title, "_", " ")
		if !mskCandidateID.MatchString(id) || !validMskCandidateTitle(c.Title) || seen[title] || c.SourceFID <= 0 ||
			c.Match != "exact_address_geometry" && c.Match != "exact_name_geometry" || c.IoU < 0.65 || c.IoU > 1 ||
			c.Match == "exact_name_geometry" && c.IoU < 0.85 || c.Eligibility != "unverified_candidate" {
			return nil, errors.New("invalid photo candidate entry")
		}
		seen[title] = true
	}
	return sc.Records, nil
}

// Recheck the exact HOITH source record against the current mapped feature's
// source-reported facts; a filename alone never becomes a building identity.
func matchedMskPhotoCandidate(f *Feature, c mskPhotoCandidate) string {
	if f == nil || c.SourceFID <= 0 || !validMskCandidateTitle(c.Title) {
		return ""
	}
	for _, fact := range f.Properties.Reported {
		s := fact.Source
		if s.URL == "https://kontikimaps.ru/how-old/cities250/datasets/" && s.SourceID == strconv.FormatInt(c.SourceFID, 10) &&
			s.Match == c.Match && s.Snapshot == "2023-11-18" && s.License == "ODbL-1.0" {
			return c.Title
		}
	}
	return ""
}
