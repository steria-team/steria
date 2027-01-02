package birds

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testPNG(t *testing.T, w int) []byte {
	t.Helper()
	var b bytes.Buffer
	if err := png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, 4))); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}
func TestIconsPrivateImportAndReplacement(t *testing.T) {
	s, env := testGuide(t)
	tc := taxon{Code: "comkin1", Scientific: fixtureMediaSci}
	taxa := taxonomy{Species: map[string]taxon{tc.Code: tc}}
	s.syncIcons(t.Context(), taxa)
	store := fixtureMediaWithBucket(t, s)
	s.syncIcons(t.Context(), taxa)
	dir := filepath.Join(s.dir, "icons")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, tc.Code+".png")
	png1 := testPNG(t, 4)
	write := func(name string, b []byte) {
		t.Helper()
		if err := os.WriteFile(name, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	write(file, png1)
	write(filepath.Join(dir, "unknown.png"), png1)
	write(filepath.Join(dir, "other.txt"), png1)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.syncIcons(ctx, taxa)
	if len(store.ops) != 0 {
		t.Fatal("upload after cancellation")
	}
	s.syncIcons(t.Context(), taxa)
	s.syncIcons(t.Context(), taxa)
	u, err := url.Parse(s.project(tc, MediaResult{}, false).IconURL)
	if err != nil || !strings.HasPrefix(u.Path, "/test/birds/v1/icons/comkin1/") || u.Query().Get("X-Amz-Expires") != "86400" || len(store.ops) != 1 || !bytes.Equal(png1, store.files[u.Path]) {
		t.Fatal("invalid or duplicate private artwork")
	}
	other := taxon{Code: tc.Code, Scientific: "Changed species"}
	s.syncIcons(t.Context(), taxonomy{Species: map[string]taxon{tc.Code: other}})
	if s.iconURL(other) != "" || iconKey(other.Code, strings.Repeat("z", 64)) != "" {
		t.Fatal("stale or untrusted icon")
	}
	for _, bad := range [][]byte{nil, []byte("bad"), png1[:len(png1)-10], testPNG(t, 1025), make([]byte, maxIconBytes+1)} {
		write(file, bad)
		s.syncIcons(t.Context(), taxa)
	}
	if len(store.ops) != 1 {
		t.Fatal("invalid PNG uploaded")
	}
	png2 := testPNG(t, 8)
	write(file, png2)
	s.syncIcons(t.Context(), taxa)
	replaced, _ := url.Parse(s.iconURL(tc))
	if len(store.files) != 1 || !bytes.Equal(store.files[replaced.Path], png2) || len(store.ops) != 3 || store.files[u.Path] != nil {
		t.Fatal("replacement lost")
	}
	config := map[string]string{"BIRDS_BUCKET_NAME": "test", "BIRDS_BUCKET_ENDPOINT": "https://fixture.invalid", "BIRDS_BUCKET_REGION": "us-east-1", "BIRDS_BUCKET_ACCESS_KEY_ID": "mock-id", "BIRDS_BUCKET_SECRET_ACCESS_KEY": "fixture"}
	reopened := Open(func(k string) string {
		if v := config[k]; v != "" {
			return v
		}
		return env(k)
	})
	if reopened.iconURL(tc) == "" || Open(env).iconURL(tc) != "" {
		t.Fatal("invalid manifest restore")
	}
	if err := os.Rename(file, file+".backup"); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(file+".backup", file); err != nil {
		t.Fatal(err)
	}
	write(file+".backup", png1)
	s.syncIcons(t.Context(), taxa)
	if len(store.ops) != 3 {
		t.Fatal("symlink followed")
	}
}

func TestIconRollbackAndPendingDeletion(t *testing.T) {
	s, _ := testGuide(t)
	store := fixtureMediaWithBucket(t, s)
	tc := taxon{Code: "comkin1", Scientific: fixtureMediaSci}
	taxa := taxonomy{Species: map[string]taxon{tc.Code: tc}}
	dir := filepath.Join(s.dir, "icons")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, tc.Code+".png"), testPNG(t, 8), 0600); err != nil {
		t.Fatal(err)
	}
	// A directory cannot be atomically overwritten by the manifest file.
	if err := os.Mkdir(filepath.Join(s.dir, "icon_manifest.json"), 0700); err != nil {
		t.Fatal(err)
	}
	s.syncIcons(t.Context(), taxa)
	if len(store.ops) != 2 || len(store.files) != 0 || s.iconURL(tc) != "" {
		t.Fatal("failed publication left a link or object")
	}
	old := icon{Scientific: tc.Scientific, Digest: strings.Repeat("1", 64), Previous: strings.Repeat("2", 64)}
	s.icons = map[string]icon{tc.Code: old}
	s.syncIcons(t.Context(), taxa)
	if len(store.ops) != 3 || s.icons[tc.Code] != old {
		t.Fatal("missing cleanup checkpoint")
	}
	good := s.media.bucket
	bad := good.client.Options()
	bad.HTTPClient = &http.Client{Transport: fixtureMediaTrip(func(*http.Request) (*http.Response, error) { return fixtureMediaReply(403, ""), nil })}
	s.media.bucket = newBirdBucket(bad, good.name)
	s.syncIcons(t.Context(), taxa)
	if s.icons[tc.Code] != old {
		t.Fatal("lost failed delete")
	}
	old.Previous = ""
	s.icons[tc.Code] = old
	s.syncIcons(t.Context(), taxa)
	if s.icons[tc.Code] != old {
		t.Fatal("published failed upload")
	}
}

func TestBundledThaiArtwork(t *testing.T) {
	s, _ := testGuide(t)
	names := map[string]string{}
	encoded, err := artwork.ReadFile("artwork/catalog.json")
	if err != nil || json.Unmarshal(encoded, &names) != nil || len(names) != 50 {
		t.Fatal("incomplete artwork catalogue")
	}
	taxa := taxonomy{Species: map[string]taxon{}}
	thaiSpecies := map[string]bool{}
	checksums := map[[32]byte]bool{}
	for code, sci := range names {
		data, err := artwork.ReadFile("artwork/" + code + ".png")
		sum := sha256.Sum256(data)
		if err != nil || !speciesID.MatchString(code) || len(strings.Fields(sci)) < 2 || len(data) > maxIconBytes || checksums[sum] {
			t.Fatal("invalid or duplicate artwork", code)
		}
		checksums[sum] = true
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil || img.Bounds() != image.Rect(0, 0, 192, 192) {
			t.Fatal("unexpected image geometry", code)
		}
		if _, _, _, a := img.At(0, 0).RGBA(); a != 0 {
			t.Fatal("opaque background", code)
		}
		taxa.Species[code] = taxon{Code: code, Scientific: sci}
		thaiSpecies[code] = true
	}
	s.syncArtwork(t.Context(), taxa, thaiSpecies)
	store := fixtureMediaWithBucket(t, s)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	s.syncArtwork(ctx, taxa, thaiSpecies)
	s.syncArtwork(t.Context(), taxa, nil)
	s.syncArtwork(t.Context(), taxonomy{}, thaiSpecies)
	if len(store.ops) != 0 {
		t.Fatal("unconfirmed species uploaded")
	}
	s.syncArtwork(t.Context(), taxa, thaiSpecies)
	s.syncArtwork(t.Context(), taxa, thaiSpecies)
	if len(store.ops) != 50 || len(store.files) != 50 {
		t.Fatal("expected one upload per matching illustration", len(store.ops))
	}
	for code, tc := range taxa.Species {
		u, err := url.Parse(s.project(tc, MediaResult{}, true).IconURL)
		data, _ := artwork.ReadFile("artwork/" + code + ".png")
		if err != nil || !bytes.Equal(store.files[u.Path], data) || u.Query().Get("X-Amz-Expires") != "86400" {
			t.Fatal("missing, altered or unsigned PNG", code)
		}
	}
	tc := taxa.Species["comkin1"]
	s.uploadIcon(t.Context(), tc, testPNG(t, 12), false)
	custom := s.icons[tc.Code]
	s.syncArtwork(t.Context(), taxa, thaiSpecies)
	if custom.BuiltIn || custom != s.icons[tc.Code] || len(store.files) != 50 || len(store.ops) != 52 {
		t.Fatal("owner override replaced by bundled artwork")
	}
}
