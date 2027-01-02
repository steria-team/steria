package main

import (
	"os"
	"testing"

	"github.com/steria-team/steria/internal/birds"
)

func TestBirdGuideOptionalServices(t *testing.T) {
	t.Setenv("MAP_RESEARCH_DIR", t.TempDir())
	t.Setenv("MAP_BIRDS_ENABLED", "")
	t.Setenv("EBIRD_API_KEY", "")
	t.Setenv("XENO_CANTO_API_KEY", "")
	for _, name := range []string{"NAME", "ENDPOINT", "REGION", "ACCESS_KEY_ID", "SECRET_ACCESS_KEY"} {
		t.Setenv("BIRDS_BUCKET_"+name, "")
	}
	if got := birds.Open(os.Getenv).Settings(); got.Available || got.Enabled || got.Audio {
		t.Fatal("missing eBird key", got)
	}
	t.Setenv("EBIRD_API_KEY", " fixture ")
	if got := birds.Open(os.Getenv).Settings(); !got.Enabled || got.Audio {
		t.Fatal("no optional media configured", got)
	}
	t.Setenv("XENO_CANTO_API_KEY", " fixture ")
	if got := birds.Open(os.Getenv).Settings(); !got.Enabled || got.Audio {
		t.Fatal("no bucket", got)
	}
	for name, value := range map[string]string{"NAME": "test", "ENDPOINT": "https://fixture.invalid", "REGION": "us-east-1", "ACCESS_KEY_ID": "sample", "SECRET_ACCESS_KEY": "sample"} {
		t.Setenv("BIRDS_BUCKET_"+name, value)
	}
	if got := birds.Open(os.Getenv).Settings(); !got.Enabled || !got.Audio {
		t.Fatal("complete media configuration", got)
	}
	t.Setenv("XENO_CANTO_API_KEY", " ")
	if got := birds.Open(os.Getenv).Settings(); !got.Enabled || got.Audio {
		t.Fatal("no xeno-canto key", got)
	}
	t.Setenv("MAP_BIRDS_ENABLED", "false")
	if got := birds.Open(os.Getenv).Settings(); got.Available || got.Enabled || got.Audio {
		t.Fatal("emergency stop", got)
	}
}
