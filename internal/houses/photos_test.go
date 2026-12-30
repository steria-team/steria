package houses

import (
	"net/url"
	"strings"
	"testing"
)

func TestPhotos(test *testing.T) {
	index, err := loadOnce()
	if err != nil {
		test.Fatal(err)
	}
	house, _ := index.Find("Невский 28")
	if house.Photo == nil || house.Photo.Author != "Nikolai Bulykin" || house.Photo.License != "CC BY-SA 4.0" {
		test.Errorf("wrong photo of the Singer house: %+v", house.Photo)
	}
	if house, _ := index.Find("проспект Медиков 10 к2"); house.Address == "" || house.Photo != nil {
		test.Errorf("expected a house without a photo, got %+v", house)
	}

	// Every photo in the file has to belong to a house and to be complete.
	photos, err := loadPhotos()
	if err != nil {
		test.Fatal(err)
	}
	used := 0
	for _, item := range index.entries {
		photo := item.house.Photo
		if photo == nil {
			continue
		}
		used++
		for _, link := range []string{photo.Source, photo.Page} {
			if parsed, err := url.Parse(link); err != nil || !strings.HasSuffix(parsed.Host, ".wikimedia.org") {
				test.Errorf("%s: bad link %q", item.house.Address, link)
			}
		}
		if known, ok := index.Photo(photo.ID); !ok || known.Source != photo.Source {
			test.Errorf("%s: photo not found by its ID", item.house.Address)
		}
		if photo.Author == "" || photo.License == "" {
			test.Errorf("%s: no credit", item.house.Address)
		}
	}
	if used != len(photos) || used < 3000 {
		test.Errorf("%d of %d photos belong to a house, expected all and at least 3000", used, len(photos))
	}
}
