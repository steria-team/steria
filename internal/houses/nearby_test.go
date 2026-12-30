package houses

import (
	"slices"
	"strings"
	"testing"
)

func TestNearby(test *testing.T) {
	// 0.001 of a degree of latitude is 111 metres.
	const rows = `Садовая улица дом 1 литера А,центр,,,,59.9000,30.3
Садовая улица дом 1 литера Б,флигель,,,,59.9001,30.3
Садовая улица дом 2 литера А,сарай,,,,59.9002,30.3
Садовая улица дом 2 литера Б,особняк,архитектор,,,59.9010,30.3
Садовая улица дом 3,Трансформаторная подстанция,,,,59.9003,30.3
Садовая улица дом 4,Гараж,архитектор,,,59.9005,30.3
Садовая улица дом 5,без координат,,,,,
Садовая улица дом 6,дальний,,,,59.9200,30.3
Садовая улица дом 1 литера А,тёзка,,,,59.9300,30.3
`
	index, err := readIndex(strings.NewReader(columns+rows), nil)
	if err != nil {
		test.Fatal(err)
	}
	for _, example := range []struct {
		address string
		near    *Point
		limit   int
		house   string
		want    []string
	}{
		{"Садовая 1", nil, 1, "центр", []string{"Гараж"}},
		{"Садовая 1", nil, -1, "центр", nil},
		{"Садовая 1", nil, 5, "центр", []string{"Гараж", "особняк", "дальний"}},
		{"Садовая 1", &Point{59.9299, 30.3}, 1, "тёзка", []string{"дальний"}},
		{"Садовая 5", nil, 5, "без координат", nil},
	} {
		house, neighbors, ok := index.Nearby(example.address, example.near, example.limit)
		var names []string
		for _, neighbor := range neighbors {
			names = append(names, neighbor.Name)
		}
		if !ok || house.Name != example.house || !slices.Equal(names, example.want) {
			test.Errorf("%s: got %q %q, want %q %q", example.address, house.Name, names, example.house, example.want)
		}
	}
	if _, neighbors, _ := index.Nearby("Садовая 1", nil, 1); neighbors[0].Distance != 56 {
		test.Errorf("distance is %d, want 56", neighbors[0].Distance)
	}
	if _, _, ok := index.Nearby("Садовая 99", nil, 5); ok {
		test.Error("found a missing house")
	}
}

func BenchmarkNearby(bench *testing.B) {
	index, err := loadOnce()
	if err != nil {
		bench.Fatal(err)
	}
	for bench.Loop() {
		index.Nearby("Невский 28", nil, 5)
	}
}

func TestNearbyAcrossLatitudeBands(test *testing.T) {
	const rows = `Садовая улица дом 1,центр,,,,59.9100,30.3000
Садовая улица дом 2,первый,,,,59.9105,30.3000
Садовая улица дом 2,второй,,,,59.9098,30.3000
Садовая улица дом 3,через границу,,,,59.9090,30.3000
Садовая улица дом 4,тот же пояс далеко,,,,59.9101,30.4000
`
	index, err := readIndex(strings.NewReader(columns+rows), nil)
	if err != nil {
		test.Fatal(err)
	}
	_, found, ok := index.Nearby("Садовая 1", nil, 2)
	if !ok || len(found) != 2 || found[0].Name != "первый" || found[0].Distance != 56 || found[1].Name != "через границу" || found[1].Distance != 111 {
		test.Fatalf("unexpected neighbors: %+v", found)
	}
}
