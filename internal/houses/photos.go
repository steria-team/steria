package houses

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/csv"
	"encoding/hex"
	"errors"
	"fmt"
	"slices"
	"strings"
)

//go:embed dataset/photos.csv.gz
var photoData []byte

const (
	// PhotoPath is where the server serves the photos, by ID.
	PhotoPath = "/v1/photo/"

	thumbnails = "https://thumb.wikimedia.org/wikipedia/commons/thumb/"
	filePages  = "https://commons.wikimedia.org/wiki/File:"
)

// Photo is a freely licensed photo from Wikimedia Commons. Whoever shows it
// has to name the author and the licence.
type Photo struct {
	// ID names the photo in the API of this server.
	ID string `json:"-"`
	// Source is a copy about 960 pixels wide on the servers of Wikimedia.
	Source                    string `json:"-"`
	URL                       string `json:"url"`
	Page                      string `json:"page"`
	Author                    string `json:"author"`
	License                   string `json:"license"`
	LicenseURL                string `json:"license_url,omitempty"`
	CheckedAt                 string `json:"checked_at,omitempty"`
	CoordinateKind            string `json:"coordinate_kind,omitempty"`
	IdentityBasis             string `json:"identity_basis,omitempty"`
	SubjectID                 string `json:"subject_id,omitempty"`
	SourceSHA1                string `json:"source_sha1,omitempty"`
	SourceSHA256              string `json:"-"`
	SourceBytes               int    `json:"-"`
	OriginalURL               string `json:"original_url,omitempty"`
	VisualScope               string `json:"visual_scope,omitempty"`
	CaptureDate               string `json:"capture_date,omitempty"`
	CurrentAppearanceVerified *bool  `json:"current_appearance_verified,omitempty"`
	Usage                     string `json:"usage,omitempty"`
	GenerationEligible        *bool  `json:"generation_eligible,omitempty"`
}

const PhotoDisplayOnly = "display_only"

// New checked map imports with share-alike rights must never be used in AI
// even if the persisted usage flag is missing. Historical embedded SPB
// rows have no CheckedAt/usage and are preserved pending separate migration.
func (p *Photo) DisplayOnly() bool {
	return p != nil && (p.Usage == PhotoDisplayOnly || p.GenerationEligible != nil && !*p.GenerationEligible ||
		p.CheckedAt != "" && strings.HasPrefix(strings.ToUpper(strings.TrimSpace(p.License)), "CC BY-SA"))
}

func (h House) CanGenerateIllustration() bool {
	return !h.IllustrationDisabled && !h.Photo.DisplayOnly() && (!h.RequiresLicensedPhoto() || h.Photo != nil)
}

// loadPhotos returns the photos by photoKey.
func loadPhotos() (map[string]*Photo, error) {
	stream, err := gzip.NewReader(bytes.NewReader(photoData))
	if err != nil {
		return nil, err
	}
	defer stream.Close()
	rows, err := csv.NewReader(stream).ReadAll()
	if err != nil {
		return nil, fmt.Errorf("read photos: %w", err)
	}
	if len(rows) == 0 || !slices.Equal(rows[0], []string{"r_adress", "lat", "lon", "thumbnail", "file", "author", "license"}) {
		return nil, errors.New("unexpected photo dataset columns")
	}
	photos := make(map[string]*Photo, len(rows)-1)
	for _, row := range rows[1:] {
		sum := sha256.Sum256([]byte(row[3]))
		id := hex.EncodeToString(sum[:8])
		photos[photoKey(row[0], row[1], row[2])] = &Photo{
			ID: id, Source: thumbnails + row[3], URL: PhotoPath + id,
			Page: filePages + row[4], Author: row[5], License: row[6],
		}
	}
	return photos, nil
}

func photoKey(address, lat, lon string) string {
	return address + "|" + lat + "|" + lon
}
