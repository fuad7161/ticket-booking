// Package config loads and validates application settings from environment variables.
package config

import (
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// Env is the deployment environment.
type Env string

const (
	EnvDev  Env = "dev"
	EnvProd Env = "prod"
)

// Config holds every setting the app needs. Load it once at startup.
type Config struct {
	Env      Env
	Addr     string // listen address, e.g. ":8082"
	BaseURL  *url.URL
	LogLevel slog.Level

	DatabaseURL    string
	DBMaxConns     int32
	MigrateOnStart bool

	SessionSecret string

	RequestTimeout  time.Duration
	ShutdownTimeout time.Duration
}

// IsProd reports whether the app runs in production.
func (c Config) IsProd() bool { return c.Env == EnvProd }

// Load reads the config from the process environment.
func Load() (Config, error) { return LoadFrom(os.Getenv) }

// LoadFrom reads the config using getenv, so tests can pass a fake environment.
func LoadFrom(getenv func(string) string) (Config, error) {
	r := reader{getenv: getenv}

	cfg := Config{
		Env:             Env(r.str("APP_ENV", "dev")),
		Addr:            listenAddr(getenv),
		DatabaseURL:     r.str("DATABASE_URL", ""),
		DBMaxConns:      int32(r.int("DB_MAX_CONNS", 10)),
		MigrateOnStart:  r.bool("MIGRATE_ON_START", false),
		SessionSecret:   r.str("SESSION_SECRET", ""),
		RequestTimeout:  r.duration("REQUEST_TIMEOUT", 15*time.Second),
		ShutdownTimeout: r.duration("SHUTDOWN_TIMEOUT", 20*time.Second),
	}
	// Render sets RENDER_EXTERNAL_URL (https://<service>.onrender.com), so
	// BASE_URL is only needed there for a custom domain.
	cfg.BaseURL = r.url("BASE_URL", r.str("RENDER_EXTERNAL_URL", "http://localhost:8082"))
	cfg.LogLevel = r.logLevel("LOG_LEVEL", "info")

	if cfg.Env != EnvDev && cfg.Env != EnvProd {
		r.fail("APP_ENV must be %q or %q, got %q", EnvDev, EnvProd, cfg.Env)
	}
	if cfg.DatabaseURL == "" {
		r.fail("DATABASE_URL is required")
	}
	if cfg.DBMaxConns < 1 {
		r.fail("DB_MAX_CONNS must be at least 1")
	}
	if cfg.IsProd() {
		if len(cfg.SessionSecret) < 32 {
			r.fail("SESSION_SECRET must be at least 32 characters in prod")
		}
		if cfg.BaseURL != nil && cfg.BaseURL.Scheme != "https" {
			r.fail("BASE_URL must use https in prod")
		}
	}

	if len(r.errs) > 0 {
		return Config{}, fmt.Errorf("invalid config:\n  %w", errors.Join(r.errs...))
	}
	return cfg, nil
}

// listenAddr picks the listen address: ADDR if set, else the PORT that hosts
// like Render inject, else :8082 for local development.
func listenAddr(getenv func(string) string) string {
	if v := strings.TrimSpace(getenv("ADDR")); v != "" {
		return v
	}
	if v := strings.TrimSpace(getenv("PORT")); v != "" {
		return ":" + v
	}
	return ":8082"
}

// reader collects every problem instead of stopping at the first, so one
// startup shows the full list of what to fix.
type reader struct {
	getenv func(string) string
	errs   []error
}

func (r *reader) fail(format string, args ...any) {
	r.errs = append(r.errs, fmt.Errorf(format, args...))
}

func (r *reader) str(key, def string) string {
	if v := strings.TrimSpace(r.getenv(key)); v != "" {
		return v
	}
	return def
}

func (r *reader) int(key string, def int) int {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil {
		r.fail("%s must be a whole number, got %q", key, v)
		return def
	}
	return n
}

func (r *reader) bool(key string, def bool) bool {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		r.fail("%s must be true or false, got %q", key, v)
		return def
	}
	return b
}

func (r *reader) duration(key string, def time.Duration) time.Duration {
	v := r.str(key, "")
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		r.fail("%s must be a positive duration like 15s, got %q", key, v)
		return def
	}
	return d
}

func (r *reader) url(key, def string) *url.URL {
	v := r.str(key, def)
	u, err := url.Parse(v)
	if err != nil || u.Scheme == "" || u.Host == "" {
		r.fail("%s must be an absolute URL like https://example.com, got %q", key, v)
		return nil
	}
	return u
}

func (r *reader) logLevel(key, def string) slog.Level {
	v := r.str(key, def)
	var l slog.Level
	if err := l.UnmarshalText([]byte(v)); err != nil {
		r.fail("%s must be debug, info, warn or error, got %q", key, v)
		return slog.LevelInfo
	}
	return l
}
