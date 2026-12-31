package pictures

import (
	"strings"
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestKinds(test *testing.T) {
	for name, want := range map[string]kind{
		"Театральный мост": bridge, "Мосты через приток Тярлевского ручья": bridge, "Строганов мост Ушаковский мост": bridge,
		"Обелиск в честь 225-летия г. Павловска": monument, `Брестский парк. Памятник "Белые журавли"`: monument,
		`Сквер. Кафе "Троицкий мост"`: building, "Дом у моста": building, "Дом компании Зингер": building, "": building,
	} {
		if kindOf(houses.House{Name: name}) != want {
			test.Errorf("%q: wrong kind", name)
		}
	}
	house := houses.House{Address: "г.Санкт-Петербург, набережная реки Мойки", Name: "Театральный мост"}
	if query := photoQuery(Cities["spb"], house); query != "Санкт-Петербург, набережная реки Мойки Театральный мост вид моста" {
		test.Errorf("unexpected query %q", query)
	}
	if !strings.Contains(describe(house), "Это мост, а не дом") {
		test.Error("the models are not told that it is a bridge")
	}
}
