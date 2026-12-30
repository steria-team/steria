package citymap

import (
	"path/filepath"
	"testing"
)

func TestMskCandidateActualArtifactAndSource(t *testing.T) {
	dir := filepath.Join("..", "..", "map-data")
	manifest := packManifest{City: "msk", FootprintsSHA256: "731e3196abae98c55c73f5f257fa4f56a9a23985598b707e3aee4914d0d94ade"}
	records, e := loadMskPhotoCandidates(dir, manifest)
	if e != nil || len(records) != 690 {
		t.Fatal(len(records), e)
	}
	manifest.FootprintsSHA256 = "changed"
	if _, e = loadMskPhotoCandidates(dir, manifest); e == nil {
		t.Fatal("stale pack accepted")
	}
	for _, c := range records {
		f := &Feature{Properties: Properties{Reported: map[string]Fact{"name": {Source: Source{URL: "https://kontikimaps.ru/how-old/cities250/datasets/", SourceID: "2981895", Match: c.Match, Snapshot: "2023-11-18", License: "ODbL-1.0"}}}}}
		if c.SourceFID == 2981895 {
			if matchedMskPhotoCandidate(f, c) != c.Title {
				t.Fatal("exact source failed", c)
			}
			c.SourceFID++
			if matchedMskPhotoCandidate(f, c) != "" {
				t.Fatal("different source accepted")
			}
		}
	}
}
func TestMskCandidateDoesNotInvalidatePhotoFingerprint(t *testing.T) {
	req := ResearchRequest{City: "msk", ID: "test", Scope: "building"}
	key := photoIdentityFingerprint(req)
	req.PhotoCandidateTitle = "File:Different.jpg"
	if photoIdentityFingerprint(req) != key {
		t.Fatal("candidate changed cache identity")
	}
}
