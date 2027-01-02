package birds

import (
	"net/http"
	"strings"
	"testing"
	"time"
)

// A known withdrawn asset must not remain visible just because a different
// candidate failed to load. Test through the persisted refresh and object
// deletion path with entirely synthetic providers and private S3 transport.
func TestRevokedOldMediaDuringReplacementFailure(t *testing.T) {
	for _, provider := range []string{"iNaturalist", "Wikimedia Commons", "xeno-canto"} {
		t.Run(provider, func(t *testing.T) {
			s := fixtureMediaService(t)
			bucket := fixtureMediaWithBucket(t, s)
			old := Media{Source: provider, Author: "Old author", Key: "birds/v1/old", ThumbnailKey: "birds/v1/old-preview", License: "CC BY", LicenseURL: "https://creativecommons.org/licenses/by/4.0/"}
			prior := asset{Scientific: fixtureMediaSci, Checked: time.Now().Add(-35 * day)}
			replies := map[string]func(*http.Request) (*http.Response, error){
				"/v1/taxa":          fixtureMediaAnswer(200, mediaEmpty),
				"/w/api.php":        fixtureMediaAnswer(200, `{"query":{"pages":{}}}`),
				"/api/3/recordings": fixtureMediaAnswer(200, `{"recordings":[]}`),
			}
			switch provider {
			case "iNaturalist":
				old.SourceURL = "https://www.inaturalist.org/photos/44308634"
				prior.Data.Photos = []Media{old}
				// Metadata explicitly excludes a previous photo via a revoked
				// license. A separate licensed candidate's download fails.
				replies["/v1/taxa"] = fixtureMediaAnswer(200, strings.Replace(mediaTaxa, `"cc-by"`, `"all-rights-reserved"`, 1))
				replies["/v1/observations"] = fixtureMediaAnswer(200, `{"results":[{"taxon":{"id":6001},"photos":[{"id":123,"license_code":"cc-by","url":"https://static.inaturalist.org/photos/123/square.jpg","attribution_name":"New author"}]}]}`)
				replies["/photos/123/medium.jpg"] = fixtureMediaAnswer(503, "temporary")
			case "Wikimedia Commons":
				old.SourceURL = "https://commons.wikimedia.org/wiki/File:Old.jpg"
				prior.Data.Photos = []Media{old}
				replies["/w/api.php"] = fixtureMediaAnswer(200, `{"query":{"pages":{"1":{"imageinfo":[{"descriptionurl":"https://commons.wikimedia.org/wiki/File:Old.jpg"},{"url":"https://upload.wikimedia.org/new.jpg","thumburl":"https://upload.wikimedia.org/preview.jpg","descriptionurl":"https://commons.wikimedia.org/wiki/File:New.jpg","extmetadata":{"Artist":{"value":"New author"},"LicenseUrl":{"value":"https://creativecommons.org/licenses/by/4.0/"}}}]}}}}`)
				replies["/new.jpg"] = fixtureMediaAnswer(503, "temporary")
			case "xeno-canto":
				old.SourceURL = "https://xeno-canto.org/2002"
				prior.Data.Recordings = []Media{old}
				replies["/api/3/recordings"] = fixtureMediaAnswer(200, `{"recordings":[{"id":"2002","gen":"Alcedo","sp":"atthis","rec":"Old author","lic":"","file":"https://xeno-canto.org/2002/download","type":"call","length":"0:41","q":"A"},{"id":"2003","gen":"Alcedo","sp":"atthis","rec":"New author","lic":"https://creativecommons.org/licenses/by/4.0/","file":"https://xeno-canto.org/2003/download","type":"song","length":"0:41","q":"A"}]}`)
				replies["/2003/download"] = fixtureMediaAnswer(503, "temporary")
			}
			bucket.files["/test/"+old.Key] = []byte("former")
			bucket.files["/test/"+old.ThumbnailKey] = []byte("former preview")
			fixtureMediaTransport(t, s, replies)
			tx := taxon{Code: "comkin1", Scientific: fixtureMediaSci}
			s.assets[tx.Code] = prior
			s.syncAsset(t.Context(), tx)
			after := s.assets[tx.Code]
			saved, err := read[asset](s.dir, "asset_"+tx.Code)
			if err != nil || !after.Retry.After(time.Now()) || len(mediaFiles(after.Data)) != 0 || len(mediaFiles(saved.Data)) != 0 || len(bucket.files) != 0 || len(after.Removed) != 0 {
				t.Fatal("withdrawn file survived replacement failure", err, len(mediaFiles(after.Data)), len(bucket.files))
			}
		})
	}
}

func TestMediaMetadataPartialFailureRetainsOnlyUnverified(t *testing.T) {
	s := fixtureMediaService(t)
	fixtureMediaWithBucket(t, s)
	old := []Media{
		{Source: "iNaturalist", SourceURL: "https://www.inaturalist.org/photos/44308634", Key: "birds/v1/revoked"},
		{Source: "iNaturalist", SourceURL: "https://www.inaturalist.org/photos/321", Key: "birds/v1/last-good"},
	}
	fixtureMediaTransport(t, s, map[string]func(*http.Request) (*http.Response, error){
		"/v1/taxa":          fixtureMediaAnswer(200, strings.Replace(mediaTaxa, `"cc-by"`, `"all-rights-reserved"`, 1)),
		"/v1/observations":  fixtureMediaAnswer(503, "temporary"),
		"/api/3/recordings": fixtureMediaAnswer(200, `{"recordings":[]}`),
	})
	fresh, err := s.media.refresh(t.Context(), fixtureMediaSci, old)
	after := mergeAsset(asset{Scientific: fixtureMediaSci, Data: MediaResult{Photos: old}}, fixtureMediaSci, fresh, err, time.Now())
	if err == nil || len(after.Data.Photos) != 1 || after.Data.Photos[0].Key != "birds/v1/last-good" {
		t.Fatal("explicit revocation lost or unrelated source outage discarded last good", err)
	}
}

func TestMediaFallbackLimitAndFreshPrecedence(t *testing.T) {
	old := []Media{{Source: "a", SourceURL: "same", Author: "old"}, {Source: "a", SourceURL: "revoked"}, {Source: "b", SourceURL: "removed"}, {Source: "a", SourceURL: "1"}, {Source: "a", SourceURL: "2"}, {Source: "a", SourceURL: "3"}, {Source: "a", SourceURL: "4"}, {Source: "a", SourceURL: "5"}}
	fresh := []Media{{Source: "a", SourceURL: "same", Author: "fresh"}}
	m := MediaResult{}
	m.exclude("revoked")
	m.markChecked("b")
	got := preserveUnverified(fresh, old, m)
	if len(got) != 5 || got[0].Author != "fresh" || got[4].SourceURL != "4" {
		t.Fatal(got)
	}
}
