package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestStartupWithOptionalServices(t *testing.T) {
	for _, key := range []string{"EBIRD_API_KEY", "GOOGLE_CLIENT_ID", "GOOGLE_CLIENT_SECRET", "YANDEX_CLIENT_ID", "YANDEX_CLIENT_SECRET", "PUBLIC_URL", "RAILWAY_PUBLIC_DOMAIN", "APP_URL", "PICTURES_PER_DAY", "PICTURES_PER_VISITOR", "BIOGRAPHIES_PER_DAY", "PURPOSES_PER_DAY", "PICTURES_BETA_ENABLED", "MAP_RESEARCH_PER_DAY", "MAP_RESEARCH_PER_VISITOR"} {
		t.Setenv(key, "")
	}
	root := t.TempDir()
	t.Setenv("PICTURES_DIR", t.TempDir())
	t.Setenv("MAP_DATA_DIR", root)
	t.Setenv("MAP_DATA_CACHE_DIR", filepath.Join(root, "geometry"))
	t.Setenv("MAP_RESEARCH_DIR", filepath.Join(root, "research"))
	t.Setenv("YANDEX_FOLDER_ID", "fixture")
	t.Setenv("YANDEX_API_KEY", "Api-Key fixture")
	t.Setenv("YANDEX_CLIENT_ID", "fixture")
	t.Setenv("YANDEX_CLIENT_SECRET", "fixture")

	listener, err := net.Listen("tcp", ":0")
	if err != nil {
		t.Fatal(err)
	}
	_, port, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PORT", port)
	t.Cleanup(func() { listener.Close() })
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	if err := run(ctx); err == nil || !strings.Contains(err.Error(), "bind") {
		t.Fatalf("expected listener error, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, "research", "research.json")); err != nil {
		t.Fatalf("research store was not initialized: %v", err)
	}
	if err := listener.Close(); err != nil {
		t.Fatal(err)
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if err := run(stopped); err != nil {
		t.Fatal(err)
	}
}

func TestPictureConfiguration(t *testing.T) {
	t.Setenv("YANDEX_API_KEY", "Api-Key fixture")
	t.Setenv("YANDEX_FOLDER_ID", "fixture")
	t.Setenv("PICTURES_DIR", t.TempDir())
	t.Setenv("PICTURES_PER_DAY", "0")
	t.Setenv("PICTURES_BETA_ENABLED", "false")
	service, err := newIllustrator()
	if err != nil || service == nil || service.BetaEnabled() {
		t.Fatalf("beta flag: %v, %v", service, err)
	}
	t.Cleanup(service.CloseAIExpenses)
	if !service.AIExpenseReady() {
		t.Fatal("production provider started without its expense journal")
	}
	for _, setting := range []string{"PICTURES_PER_DAY", "PICTURES_BETA_ENABLED", "YANDEX_API_KEY", "PICTURES_DIR"} {
		t.Run(setting, func(t *testing.T) {
			value := "invalid"
			if setting == "YANDEX_API_KEY" || setting == "PICTURES_DIR" {
				value = ""
			}
			t.Setenv(setting, value)
			if value, err := newIllustrator(); err == nil || value != nil {
				t.Fatalf("unexpected service: %v, %v", value, err)
			}
		})
	}
	t.Setenv("PURPOSES_PER_DAY", "-1")
	if purpose, err := newPurposes(service); purpose != nil || err == nil {
		t.Fatal("accepted invalid daily limit")
	}
	t.Setenv("BIOGRAPHIES_PER_DAY", "bad")
	if newBiographer(service) != nil {
		t.Fatal("accepted invalid biography limit")
	}
	if purpose, err := newPurposes(nil); purpose != nil || err != nil {
		t.Fatal("purposes without picture settings")
	}
	if newBiographer(nil) != nil {
		t.Fatal("biographer without picture settings")
	}
}
