package pictures

import (
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/citymap"
)

func TestShortAndYoStreetNames(t *testing.T) {
	for _, c := range []struct {
		target, raw string
		same        bool
	}{
		{"улица Большая Ордынка, 5", "Москва, ул. Б. Ордынка, д. 5", true},
		{"улица Большая Ордынка, 5", "Москва, Б. Ордынка ул., 5", true},
		{"Малый Козихинский переулок, 7", "М. Козихинский пер., 7", true},
		{"улица Академика Королёва, 12", "ул. Академика Королева, 12", true},
		{"улица Академика Королева, 12", "ул. Академика Королёва, 12", true},
		{"улица Большая Ордынка, 5", "ул. М. Ордынка, 5", false},
		{"улица Большая Ордынка, 5", "ул. Ордынка, 5", false},
		{"улица Большая Ордынка, 5", "ул. Б. Ордынка, 5 стр. 1", false},
		{"улица Большая Ордынка, 5", "пер. Б. Ордынка, 5", false},
		{"улица Большая Ордынка, 5", "ул. Б. Ордынка, 5; ул. Большая Ордынка, 7", false},
		{"Бронная улица, 5", "Большая Бронная улица, 5", false},
		{"Бронная улица, 5", "Б. Бронная улица, 5", false},
		{"Ямская улица, 5", "1-я Ямская улица, 5", false},
		{"Пятницкая улица, 5", "Новая Пятницкая улица, 5", false},
		{"Пятницкая улица, 5", "Москва, Пятницкая улица, 5", true},
		{"Нижняя Масловка улица, 5", "ул. Н. Масловка, 5", false},
	} {
		if got := researchRussianAddressMatch(c.target, c.raw); got != c.same {
			t.Errorf("%q and %q: %v", c.target, c.raw, got)
		}
	}
	if !researchRussianTitleAddressConflict("улица Большая Ордынка, 5", "ул. Б. Ордынка, 7") {
		t.Error("another house with a short street name is not a conflict")
	}
	req := citymap.ResearchRequest{City: "msk", Scope: "building", Address: "улица Академика Королёва, 12"}
	page := strings.Repeat("Вступление без адреса. ", 60) + "Дом построен в 1960 году. Москва, ул. Академика Королева, д. 12."
	if moscowSourceEvidence(req, page) == "" {
		t.Error("the page with е instead of ё is not found")
	}
	first, second, ok := researchRussianQueryAddress("улица Академика Королёва, 12")
	if !ok || !strings.Contains(first, "королёва") || !strings.Contains(second, "королёва") {
		t.Errorf("the query lost the spelling of the map: %s | %s", first, second)
	}
}
