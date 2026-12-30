package houses

import "testing"

func TestPurpose(test *testing.T) {
	for name, want := range map[string]Purpose{
		"Жилой дом":           {Now: "Жилой дом"},
		"многоквартирный дом": {Now: "Многоквартирный жилой дом"},
		"Трансформаторная подстанция электросети":                {Now: "Трансформаторная подстанция"},
		"Доходный дом А. С. Апраксина":                           {Was: "Доходный дом"},
		"Доходный дом - Доходный дом Г. А. Гейзе":                {Was: "Доходный дом"},
		"Особняк Е. Е. Бранденбурга - Офисный центр . Жилой дом": {Now: "Жилой дом", Was: "Особняк"},
		"Приют - Школа N 5":                                      {Now: "Школа", Was: "Приют"},
		// The first use that says something, and the last era says nothing.
		"Дом Гмызовой - Библиотека": {Now: "Библиотека"},
		"Школа - ООО Ромашка":       {Was: "Школа"},
		// The building within a complex, but not the shop on its first floor.
		"Завод ЗВЕЗДА. Столовая":           {Now: "Столовая"},
		"Дом культуры им. А. М. Горького":  {Now: "Дом культуры"},
		"Общежитие. Кафе":                  {Now: "Общежитие"},
		"Дворец культуры":                  {Now: "Дом культуры"},
		"Жилой дом (подвергся разрушению)": {Was: "Жилой дом"},
		"Жилой дом при здании управления":  {Now: "Жилой дом"},
	} {
		got := House{Name: name}.KnownPurpose()
		if got == nil || got.Now != want.Now || got.Was != want.Was {
			test.Errorf("%s: got %+v, want %+v", name, got, want)
		}
	}
	for _, name := range []string{"", "Нежилое здание", "Дом Зингера", "Объект незавершенного строительства", "Дом арх. Брюллова (по Кадетской линии)"} {
		if got := (House{Name: name}).KnownPurpose(); got != nil {
			test.Errorf("%q: got %+v, want nothing", name, got)
		}
	}
}

func TestStreetWord(test *testing.T) {
	for address, want := range map[string]string{
		"191186, г.Санкт-Петербург, Большая Конюшенная улица, дом 5, литера А": "конюшенная",
		"199178, г.Санкт-Петербург, 10-я линия В.О., дом 23, литера А":         "линия",
	} {
		if got := (House{Address: address}).StreetWord(); got != want {
			test.Errorf("%s: got %q, want %q", address, got, want)
		}
	}
}
