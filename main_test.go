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

func TestVisitors(test *testing.T) {
	test.Setenv("RAILWAY_PUBLIC_DOMAIN", "api.example")
	if visitors, err := newVisitors("5000"); visitors != nil || err != nil {
		test.Errorf("nothing is set up: got %v, %v", visitors, err)
	}
	test.Setenv("GOOGLE_CLIENT_ID", "id")
	if visitors, err := newVisitors("5000"); visitors != nil || err == nil {
		test.Error("accepted a client without a secret")
	}
	test.Setenv("GOOGLE_CLIENT_SECRET", " secret\n")
	visitors, err := newVisitors("5000")
	if err != nil || len(visitors.Providers()) != 1 {
		test.Fatalf("got %v, %v", visitors, err)
	}
	test.Setenv("PICTURES_PER_VISITOR", "many")
	if _, err := newVisitors("5000"); err == nil {
		test.Error("accepted an invalid limit")
	}
}
