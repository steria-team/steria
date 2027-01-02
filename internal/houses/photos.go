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
	// Source is usually a remote Wikimedia preview; for an embedded local
	// asset it identifies the original source file.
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
	// LocalAsset is an exact, offline reviewed preview. Never serialize a local path.
	LocalAsset string `json:"-"`
	// Usage marks a pinned original. It is internal: drawings do not depend on
	// the licence of a photo, so the app has nothing to switch off.
	Usage string `json:"-"`
}

const PhotoDisplayOnly = "display_only"

// DisplayOnly tells the pinned originals, which have a cache of their own,
// from the other photos. It does not limit drawings.
func (p *Photo) DisplayOnly() bool {
	return p != nil && p.Usage == PhotoDisplayOnly
}

// CanGenerateIllustration is the same for every city: a photo is not needed,
// because the drawing searches for photos itself. An unnamed contour without
// a house number is the exception, as there is nothing to search for.
func (h House) CanGenerateIllustration() bool {
	return !h.RequiresLicensedPhoto() || h.Photo != nil || !GenericBuildingLabel(h.Name) ||
		strings.ContainsAny(h.Address, "0123456789") && !GenericBuildingLabel(h.Address)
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
