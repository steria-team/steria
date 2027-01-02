package birds

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"encoding/json"
	"image/png"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"strings"
)

// Original Steria artwork or owner-supplied PNGs only. Never derive
// marker artwork by cropping or tracing a licensed photograph.
type icon struct {
	Scientific, Digest string
	BuiltIn            bool   `json:",omitempty"`
	Previous           string `json:",omitempty"`
}

func iconKey(code, digest string) string {
	if len(digest) != sha256.Size*2 || !speciesID.MatchString(code) {
		return ""
	}
	if _, err := hex.DecodeString(digest); err != nil {
		return ""
	}
	return "birds/v1/icons/" + code + "/" + digest + ".png"
}
func (s *Service) iconURL(t taxon) string {
	s.mu.RLock()
	i, ok := s.icons[t.Code]
	s.mu.RUnlock()
	if !ok || i.Scientific != t.Scientific {
		return ""
	}
	return s.media.bucket.sign(iconKey(t.Code, i.Digest))
}

const maxIconBytes = 1 << 20

func iconBytes(root *os.Root, name string) []byte {
	info, err := root.Lstat(name)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxIconBytes {
		return nil
	}
	f, err := root.Open(name)
	if err != nil {
		return nil
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxIconBytes+1))
	if err != nil || len(data) > maxIconBytes {
		return nil
	}
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width > 1024 || cfg.Height > 1024 {
		return nil
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		return nil
	}
	return data
}

// One writer in syncLoop. Publish immutable manifests only after the PUT
// and atomic local checkpoint. Missing input is not a deletion request.
func (s *Service) syncIcons(ctx context.Context, taxa taxonomy) {
	if s.media.bucket == nil {
		return
	}
	dir := filepath.Join(s.dir, "icons")
	if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return
	}
	defer root.Close()
	entries, _ := fs.ReadDir(root.FS(), ".")
	for _, entry := range entries {
		if ctx.Err() != nil {
			return
		}
		code, pngFile := strings.CutSuffix(entry.Name(), ".png")
		t, known := taxa.Species[code]
		if !pngFile || !known || t.Code != code || !speciesID.MatchString(code) || t.Scientific == "" {
			continue
		}
		data := iconBytes(root, entry.Name())
		if data != nil {
			s.uploadIcon(ctx, t, data, false)
		}
	}
}

// These are original illustrations for a starter set of Thai species.
// Membership and identity must both match live eBird data before upload.
//
//go:embed artwork/catalog.json artwork/*.png
var artwork embed.FS

func (s *Service) syncArtwork(ctx context.Context, taxa taxonomy, thaiSpecies map[string]bool) {
	if s.media.bucket == nil {
		return
	}
	var names map[string]string
	catalog, _ := artwork.ReadFile("artwork/catalog.json")
	if json.Unmarshal(catalog, &names) != nil {
		return
	}
	for code, scientific := range names {
		if ctx.Err() != nil {
			return
		}
		t := taxa.Species[code]
		if !thaiSpecies[code] || t.Code != code || t.Scientific != scientific {
			continue
		}
		// An owner-supplied illustration always takes priority, even when the
		// original PNG has since been removed from the input folder.
		if old, ok := s.icons[code]; ok && !old.BuiltIn {
			continue
		}
		data, err := artwork.ReadFile("artwork/" + code + ".png")
		if err == nil {
			s.uploadIcon(ctx, t, data, true)
		}
	}
}

func (s *Service) uploadIcon(ctx context.Context, t taxon, data []byte, builtIn bool) {
	code := t.Code
	old := s.icons[code]
	if previous := iconKey(code, old.Previous); previous != "" && old.Previous != old.Digest {
		if s.media.bucket.remove(ctx, previous) != nil {
			return
		}
		old.Previous = ""
		if !s.publishIcon(code, old) {
			return
		}
	}
	hash := sha256.Sum256(data)
	digest := hex.EncodeToString(hash[:])
	// A change of taxon with unchanged art must not silently relabel it.
	if digest == old.Digest {
		return
	}
	key := iconKey(code, digest)
	if s.media.bucket.put(ctx, key, "image/png", data) != nil {
		return
	}
	current := icon{Scientific: t.Scientific, Digest: digest, Previous: old.Digest, BuiltIn: builtIn}
	if !s.publishIcon(code, current) {
		_ = s.media.bucket.remove(ctx, key)
		return
	}
	if previous := iconKey(code, old.Digest); previous != "" && s.media.bucket.remove(ctx, previous) == nil {
		current.Previous = ""
		s.publishIcon(code, current)
	}
}

func (s *Service) publishIcon(code string, i icon) bool {
	next := maps.Clone(s.icons)
	if next == nil {
		next = map[string]icon{}
	}
	next[code] = i
	if save(s.dir, "icon_manifest", next) != nil {
		return false
	}
	s.mu.Lock()
	s.icons = next
	s.mu.Unlock()
	return true
}
