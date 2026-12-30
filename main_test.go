package main

import (
	"context"
	"testing"
)

func TestInvalidPort(test *testing.T) {
	for _, value := range []string{"0", "-1", "65536", "http"} {
		test.Setenv("PORT", value)
		if err := run(context.Background()); err == nil {
			test.Errorf("accepted invalid PORT %q", value)
		}
	}
}
