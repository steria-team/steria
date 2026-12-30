package houses

import (
	"runtime"
	"sync"
	"testing"
)

// loadOnce shares the dataset between the tests: reading it is most of their
// time, and nothing changes an index after that.
var loadOnce = sync.OnceValues(Load)

func TestDatasetRoundTrip(test *testing.T) {
	index, err := loadOnce()
	if err != nil {
		test.Fatal(err)
	}
	var addresses []string
	for word, entries := range index.byWord {
		for _, item := range entries {
			if item.street[0] == word {
				addresses = append(addresses, item.house.Address)
			}
		}
	}
	if len(addresses) < 100000 {
		test.Fatalf("only %d houses indexed, expected at least 100000", len(addresses))
	}

	// Every address takes a minute under the race detector, so CI checks them
	// all without it and runs the detector with -short.
	step := 1
	if testing.Short() {
		step = 20
	}

	// The server searches from many goroutines as well.
	workers := runtime.GOMAXPROCS(0)
	var group sync.WaitGroup
	for worker := range workers {
		group.Go(func() {
			for position := worker * step; position < len(addresses); position += workers * step {
				expected := addresses[position]
				for _, query := range []string{expected, expected + ", Санкт-Петербург"} {
					found, ok := index.Find(query)
					if !ok || found.Address != expected {
						test.Errorf("query %q returned %q, found=%v", query, found.Address, ok)
						return
					}
				}
			}
		})
	}
	group.Wait()
	test.Logf("1 of every %d of %d addresses round-tripped", step, len(addresses))
}
