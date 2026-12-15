package config

import (
	"strings"
	"testing"
	"time"
)

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

func TestLoadDefaults(t *testing.T) {
	cfg, err := LoadFrom(env(map[string]string{"DATABASE_URL": "postgres://x"}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if cfg.Env != EnvDev || cfg.Addr != ":8080" || cfg.RequestTimeout != 15*time.Second {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	if cfg.BaseURL.String() != "http://localhost:8080" {
		t.Fatalf("unexpected base URL: %s", cfg.BaseURL)
	}
}

func TestLoadReportsAllProblems(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{
		"APP_ENV":      "prod",
		"DB_MAX_CONNS": "lots",
		"BASE_URL":     "http://example.com",
	}))
	if err == nil {
		t.Fatal("expected an error")
	}
	for _, want := range []string{"DATABASE_URL is required", "DB_MAX_CONNS", "SESSION_SECRET", "https"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error should mention %q, got:\n%v", want, err)
		}
	}
}

func TestLoadProdValid(t *testing.T) {
	_, err := LoadFrom(env(map[string]string{
		"APP_ENV":        "prod",
		"DATABASE_URL":   "postgres://x",
		"BASE_URL":       "https://example.com",
		"SESSION_SECRET": strings.Repeat("s", 32),
	}))
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}
