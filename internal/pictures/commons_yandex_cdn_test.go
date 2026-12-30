package pictures

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"net/url"
	"reflect"
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func fixtureCommonsUpload(name string, thumb bool) string {
	shard := md5.Sum([]byte(name))
	h := hex.EncodeToString(shard[:])
	escaped := url.PathEscape(name)
	prefix := "https://upload.wikimedia.org/wikipedia/commons/"
	if thumb {
		return prefix + "thumb/" + h[:1] + "/" + h[:2] + "/" + escaped + "/960px-" + escaped
	}
	return prefix + h[:1] + "/" + h[:2] + "/" + escaped
}

func TestYandexCommonsCanonicalUploadTitle(t *testing.T) {
	for _, test := range []struct {
		url, want string
	}{
		{"https://upload.wikimedia.org/wikipedia/commons/5/56/Moscow_Kakhovka_Street_14_k1_2025-03_593.jpg", "File:Moscow Kakhovka Street 14 k1 2025-03 593.jpg"},
		{"https://upload.wikimedia.org/wikipedia/commons/thumb/5/56/Moscow_Kakhovka_Street_14_k1_2025-03_593.jpg/960px-Moscow_Kakhovka_Street_14_k1_2025-03_593.jpg", "File:Moscow Kakhovka Street 14 k1 2025-03 593.jpg"},
		{"https://upload.wikimedia.org/wikipedia/commons/e/ef/%D0%9A%D0%B0%D0%B7%D0%B0%D0%BD%D1%81%D0%BA%D0%B8%D0%B9_%D1%81%D0%BE%D0%B1%D0%BE%D1%80_%28%D0%9C%D0%BE%D1%81%D0%BA%D0%B2%D0%B0%29.JPG", "File:Казанский собор (Москва).JPG"},
		{fixtureCommonsUpload("Казанский_собор_(Москва).JPG", true), "File:Казанский собор (Москва).JPG"},
		{"https://upload.wikimedia.org/wikipedia/commons/d/d9/Test.png", "File:Test.png"},
		{"https://upload.wikimedia.org/wikipedia/commons/6/6f/A%2BC.jpg", "File:A+C.jpg"},
	} {
		if got := yandexCommonsImageTitle(test.url); got != test.want {
			t.Errorf("%q => %q; want %q", test.url, got, test.want)
		}
	}
}

func TestYandexCommonsUploadRejectNoncanonicalAndUnsafe(t *testing.T) {
	raw := fixtureCommonsUpload("Example_Museum_facade.jpg", false)
	thumb := fixtureCommonsUpload("Example_Museum_facade.jpg", true)
	bad := []string{
		strings.Replace(raw, "https://", "http://", 1),
		strings.Replace(raw, "upload.wikimedia.org", "upload.wikimedia.org.evil.test", 1),
		strings.Replace(raw, "upload.wikimedia.org", "evil.test@upload.wikimedia.org", 1),
		strings.Replace(raw, "upload.wikimedia.org", "upload.wikimedia.org:443", 1),
		strings.Replace(raw, "upload.wikimedia.org", "upload.wikimedia.org.", 1),
		strings.Replace(raw, "commons/", "en/", 1),
		strings.Replace(raw, "commons/", "ru/", 1),
		strings.Replace(raw, "commons/", "commons/archive/", 1),
		strings.Replace(raw, "commons/", "commons//", 1),
		strings.Replace(raw, "/d/d2/", "/a/a1/", 1),
		raw + "?x=1", raw + "?", raw + "#x", raw + "#",
		raw + "/", raw + "/./x.jpg",
		strings.Replace(raw, "facade.jpg", "folder%2Ffacade.jpg", 1),
		strings.Replace(raw, "facade.jpg", "folder%5cfacade.jpg", 1),
		strings.Replace(raw, "facade.jpg", "folder%252Ffacade.jpg", 1),
		fixtureCommonsUpload("File:Injected.jpg", false),
		fixtureCommonsUpload("A|B.jpg", false),
		fixtureCommonsUpload("A%2FB.jpg", false),
		fixtureCommonsUpload("A_B.svg", false),
		fixtureCommonsUpload("A_B.gif", true),
		fixtureCommonsUpload("White Space.jpg", false),
		fixtureCommonsUpload("A\\B.jpg", false),
		fixtureCommonsUpload("Thing.jpg.exe", false),
		fixtureCommonsUpload("A‮B.jpg", false),
		fixtureCommonsUpload("A\nB.jpg", false),
		strings.Replace(thumb, "960px-", "0px-", 1),
		strings.Replace(thumb, "960px-", "0960px-", 1),
		strings.Replace(thumb, "960px-", "99999px-", 1),
		strings.Replace(thumb, "960px-", "-2px-", 1),
		strings.Replace(thumb, "960px-", "lossy-page1-960px-", 1),
		strings.Replace(thumb, "960px-Example", "960px-Wrong", 1),
		strings.Replace(thumb, "960px-Example_Museum_facade.jpg", "960px-thumbnail.jpg", 1),
		strings.TrimSuffix(thumb, "/960px-Example_Museum_facade.jpg"),
		thumb + "/extra.jpg",
	}
	for _, input := range bad {
		if got := yandexCommonsImageTitle(input); got != "" {
			t.Errorf("accepted noncanonical/unsafe hint %q => %q", input, got)
		}
	}
}

func TestYandexCommonsUploadCandidatesPreserveOrderAndCap(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", ExplicitPhoto: true, AllowYandexPhotoDiscovery: true, Name: "Example Museum"}
	calls := 0
	discover := func(_ context.Context, _ string) ([]WebPhoto, error) {
		calls++
		return []WebPhoto{
			{Page: "https://en.wikipedia.org/wiki/Example", Image: fixtureCommonsUpload("First.jpg", false)},
			{Page: "https://commons.wikimedia.org/wiki/File:First.jpg", Image: fixtureCommonsUpload("First.jpg", true)},
			{Page: "https://commons.wikimedia.org/wiki/File:Second.jpg", Image: fixtureCommonsUpload("NotChosen.jpg", false)},
			{Page: "https://commons.wikimedia.org/wiki/Category:Example", Image: fixtureCommonsUpload("Third.png", true)},
			{Page: "https://evil.test/page", Thumbnail: fixtureCommonsUpload("IgnoreThumbnail.jpg", true)},
			{Page: "https://commons.wikimedia.org/wiki/File:Fourth.jpg?bad=1", Image: fixtureCommonsUpload("Fourth.jpg", false)},
			{Image: fixtureCommonsUpload("Fifth.jpg", false)},
		}, nil
	}
	got, err := yandexCommonsTitles(t.Context(), req, discover)
	if err != nil || calls != 1 || !reflect.DeepEqual(got, []string{"File:First.jpg", "File:Second.jpg", "File:Third.png", "File:Fourth.jpg"}) {
		t.Fatal(got, err, calls)
	}
	results := make([]WebPhoto, 21)
	results[20].Image = fixtureCommonsUpload("TooLate.jpg", false)
	got, err = yandexCommonsTitles(t.Context(), req, func(context.Context, string) ([]WebPhoto, error) { return results, nil })
	if err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestYandexCommonsUploadHintStillRequiresIndependentMetadata(t *testing.T) {
	for _, tc := range []struct {
		name   string
		modify func(*commonsPage)
		want   string
	}{
		{"verified", func(*commonsPage) {}, "eligible"},
		{"display only", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "CC BY-SA 4.0"}
			p.ImageInfo[0].ExtMetadata["LicenseUrl"] = commonsMeta{Value: "https://creativecommons.org/licenses/by-sa/4.0/"}
		}, "display_only"},
		{"wrong returned title", func(p *commonsPage) { p.Title = "File:Different.jpg" }, ""},
		{"wrong subject", func(p *commonsPage) {
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Other Museum exterior"}
		}, ""},
		{"interior", func(p *commonsPage) {
			p.Title = "File:Example Museum facade.jpg"
			p.ImageInfo[0].ExtMetadata["ImageDescription"] = commonsMeta{Value: "Example Museum interior inside exhibition"}
		}, ""},
		{"unlicensed", func(p *commonsPage) { p.ImageInfo[0].ExtMetadata["LicenseShortName"] = commonsMeta{Value: "Non-free"} }, ""},
		{"no author", func(p *commonsPage) { delete(p.ImageInfo[0].ExtMetadata, "Artist") }, ""},
		{"distant", func(p *commonsPage) { p.Coordinates[0].Lat = 9.51 }, ""},
		{"wrong returned URL", func(p *commonsPage) { p.ImageInfo[0].ThumbURL = "https://evil.test/unsafe.jpg" }, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := citymap.ResearchRequest{City: "msk", Scope: "building", ExplicitPhoto: true, AllowYandexPhotoDiscovery: true, Name: "Example Museum", Lat: 9.5, Lon: 100}
			paid := 0
			discover := func(context.Context, string) ([]WebPhoto, error) {
				paid++
				return []WebPhoto{{Image: fixtureCommonsUpload("Example_Museum_facade.jpg", true), Page: "https://en.wikipedia.org/wiki/Example", Thumbnail: "https://evil.test/thumbnail.jpg"}}, nil
			}
			candidate := managedCandidate("Example Museum facade", "Example Museum exterior")
			tc.modify(&candidate)
			var calls []url.Values
			got, err := findCommonsBuildingPhoto(t.Context(), req, commonsMock(t, [][]commonsPage{nil, nil, {candidate}}, &calls), discover)
			if err != nil || paid != 1 || len(calls) != 3 || calls[2].Get("titles") != "File:Example Museum facade.jpg" {
				t.Fatal(got, err, paid, calls)
			}
			if tc.want == "" {
				if got != nil {
					t.Fatalf("accepted unsafe metadata: %+v", got)
				}
			} else if got == nil || (tc.want == "display_only") != (got.Usage == "display_only") {
				t.Fatalf("got %+v; want %s", got, tc.want)
			}
			// A previously completed free miss uses one Commons metadata
			// lookup, not another pair of free searches.
			req.YandexPhotoSkipFree = true
			calls = nil
			paid = 0
			_, err = findCommonsBuildingPhoto(t.Context(), req, commonsMock(t, [][]commonsPage{{candidate}}, &calls), discover)
			if err != nil || paid != 1 || len(calls) != 1 {
				t.Fatal(err, paid, calls)
			}
		})
	}
}

func TestYandexCommonsUploadCannotBypassExactMoscowCorpus(t *testing.T) {
	req := citymap.ResearchRequest{City: "msk", Scope: "building", ExplicitPhoto: true, AllowYandexPhotoDiscovery: true, Address: "улица Каховка, 14 к1", Lat: 9.5, Lon: 100}
	for _, test := range []struct {
		name, title, description string
		accepted                 bool
	}{
		{"single exact corpus", "Kakhovka Street 14 k1 facade", "Kakhovka Street 14 k1 exterior", true},
		{"same street wrong corpus", "Kakhovka Street 14 k2 facade", "Kakhovka Street 14 k2 exterior", false},
		{"conflicting number", "Kakhovka Street 14 k1 facade", "Kakhovka Street 14 k2 exterior", false},
		{"several towers", "Kakhovka Street 14 k1 facade", "Kakhovka Street 14 k1 four towers exterior", false},
		{"nearby unknown", "Kakhovka Street 14 k1", "Kakhovka Street 14 k1", false},
	} {
		t.Run(test.name, func(t *testing.T) {
			candidate := managedCandidate(test.title, test.description)
			filename := strings.TrimPrefix(candidate.Title, "File:")
			discover := func(context.Context, string) ([]WebPhoto, error) {
				return []WebPhoto{{Image: fixtureCommonsUpload(filename, false), Page: "https://ru.wikipedia.org/wiki/Музей"}}, nil
			}
			var calls []url.Values
			got, err := findCommonsBuildingPhoto(t.Context(), req, commonsMock(t, [][]commonsPage{nil, nil, {candidate}}, &calls), discover)
			if err != nil || len(calls) != 3 || (got != nil) != test.accepted {
				t.Fatal(got, err, calls)
			}
		})
	}
}
