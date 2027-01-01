package houses

import (
	"strings"
	"testing"
)

func TestInventoryPhotoHousesBoundedCanonical(t *testing.T) {
	idx, e := Load()
	if e != nil {
		t.Fatal(e)
	}
	h, ok := idx.Find("Невский 28")
	if !ok || h.Photo == nil {
		t.Fatal("known catalog photo absent")
	}
	ids := map[string]bool{h.Photo.ID: true}
	rows, ok := idx.InventoryPhotoHouses(ids, 250000, 32)
	if !ok || len(rows[h.Photo.ID]) == 0 {
		t.Fatal(ok, rows)
	}
	seen := map[string]bool{}
	for _, row := range rows[h.Photo.ID] {
		if row.Photo.ID != h.Photo.ID || seen[row.ID()] {
			t.Fatal("duplicate or wrong association")
		}
		seen[row.ID()] = true
	}
	if !seen[h.ID()] {
		t.Fatal("known exact row missing")
	}
	if _, ok = idx.InventoryPhotoHouses(ids, 1, 32); ok {
		t.Fatal("scan cap ignored")
	}
	if _, ok = (*Index)(nil).InventoryPhotoHouses(ids, 1, 32); ok {
		t.Fatal("nil index")
	}
	// Duplicate canonical ID is excluded and a shared image stops at max+1.
	fake := &Index{byID: map[string]*entry{}}
	for i := 0; i < 4; i++ {
		h := House{Address: strings.Repeat("A", i+1), Photo: &Photo{ID: "fixture"}}
		x := &entry{house: h}
		fake.entries = append(fake.entries, x)
		fake.byID[h.ID()] = x
	}
	r, ok := fake.InventoryPhotoHouses(map[string]bool{"fixture": true}, 10, 1)
	if !ok || len(r["fixture"]) != 2 {
		t.Fatal(ok, r)
	}
}
