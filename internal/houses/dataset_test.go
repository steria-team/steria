package houses

import "testing"

func TestDatasetRoundTrip(test *testing.T) {
	if testing.Short() {
		test.Skip("checking every indexed address")
	}
	index, err := Load()
	if err != nil {
		test.Fatal(err)
	}
	count := 0
	for word, entries := range index.byWord {
		for _, item := range entries {
			if item.street[0] != word {
				continue
			}
			count++
			expected := item.house.Address
			for _, query := range []string{expected, expected + ", Санкт-Петербург"} {
				found, ok := index.Find(query)
				if !ok || found.Address != expected {
					test.Fatalf("query %q returned %q, found=%v", query, found.Address, ok)
				}
			}
		}
	}
	if count < 100000 {
		test.Fatalf("only %d houses indexed, expected at least 100000", count)
	}
	test.Logf("%d addresses round-tripped", count)
}
