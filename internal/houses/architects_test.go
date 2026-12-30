package houses

import (
	"strings"
	"testing"
)

func TestArchitectKey(test *testing.T) {
	for _, same := range [][]string{
		{"Сюзор П. Ю.", "П. Ю. Сюзор", " Сюзор П.Ю"},
		{"Гоген фон А. И.", "Гоген А. И. фон"},
		{"Шрётер В. А.", "Шретер В. А."},
		{"Кваренги Д.", "Кваренги Дж.", "Джакомо Кваренги."},
	} {
		for _, name := range same {
			if key := architectKey(name); key == "" || key != architectKey(same[0]) {
				test.Errorf("%q: got %q", name, key)
			}
		}
	}
	for _, pair := range [][2]string{
		{"Иванов А. В.", "Иванов В. А."},
		{"Косяков Вас. А.", "Косяков Вл. А."},
		{"Трезини Д.", "Трезини Дж."},
	} {
		if architectKey(pair[0]) == architectKey(pair[1]) {
			test.Errorf("%q and %q are different people", pair[0], pair[1])
		}
	}
	for _, name := range []string{"", "ТП", "ТП серия 137", "не установлен", "Неизвестен", "В. А."} {
		if key := architectKey(name); key != "" {
			test.Errorf("%q: got %q", name, key)
		}
	}
	if architectKey("Тпрунов А. А.") == "" {
		test.Error("a name that begins like a standard design")
	}
}

func TestWorks(test *testing.T) {
	const header = "r_adress,r_name,r_architect,r_style,r_years_string,lat,lon\n"
	index, err := readIndex(strings.NewReader(header+
		`"Невский проспект, дом 3, литера А",,Иной И. И.,,,59.9,30.3
"Невский проспект, дом 2, литера А",,"Зодчий А. Б., Иной И. И.",,до 1850,59.9,30.3
"Невский проспект, дом 1, литера Б",,Зодчий А. Б.,,1901-1903,59.9,30.3
"Невский проспект, дом 1, литера А",,А. Б. Зодчий,,1901-1903,59.9,30.3
"Невский проспект, дом 1, литера В",Флигель,Зодчий А. Б.,,1905,59.9,30.3
"Невский проспект, дом 1, литера А",,Зодчий А. Б.,,1910,59.7,30.3
"Невский проспект, дом 5, литера А",,"Зодчий А. Б., Зодчий А.Б.",,,59.9,30.3
`), nil)
	if err != nil {
		test.Fatal(err)
	}
	var got []string
	for _, house := range index.Works("Зодчий А. Б.") {
		got = append(got, house.Address+" "+house.Name+" "+house.begun())
	}
	want := []string{
		"Невский проспект, дом 2, литера А  1850",
		"Невский проспект, дом 1, литера А  1901",
		"Невский проспект, дом 1, литера В Флигель 1905",
		"Невский проспект, дом 1, литера А  1910",
		"Невский проспект, дом 5, литера А  9999",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		test.Errorf("got\n%s", strings.Join(got, "\n"))
	}
}
