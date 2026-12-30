package main

import (
	"testing"

	"github.com/steria-team/steria/internal/houses"
)

func TestTrialHousesExist(test *testing.T) {
	index, err := houses.Load()
	if err != nil {
		test.Fatal(err)
	}
	for _, item := range trial {
		if house, ok := index.Find(item.address); !ok || house.Address != item.address {
			test.Errorf("%s: found %q", item.address, house.Address)
		}
	}
}
