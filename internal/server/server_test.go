package server

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/config"
	"bookingapp/internal/store"
	"bookingapp/web/components/landing"
)

type fakeDB struct{ err error }

func (f fakeDB) Ping(context.Context) error { return f.err }

// fakeQueries implements only what the handlers under test call. The
// embedded interface satisfies the rest (calling it would panic), so adding
// queries doesn't break this fake.
type fakeQueries struct {
	store.Querier
	err error
}

func (f fakeQueries) Ping(context.Context) (int32, error) { return 1, f.err }

func (f fakeQueries) GetProviderBySlug(context.Context, string) (store.Provider, error) {
	return store.Provider{}, pgx.ErrNoRows
}

var _ store.Querier = fakeQueries{}

func newTestHandler(dbErr error) http.Handler {
	return New(Deps{
		Config:  config.Config{Env: config.EnvDev, BaseURL: &url.URL{Scheme: "http", Host: "localhost"}, RequestTimeout: 5 * time.Second},
		Logger:  slog.New(slog.NewTextHandler(io.Discard, nil)),
		Clock:   clock.NewFake(time.Date(2026, 1, 1, 9, 0, 0, 0, time.UTC)),
		DB:      fakeDB{err: dbErr},
		Queries: fakeQueries{},
	})
}

func do(h http.Handler, method, path string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, nil)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestHealthz(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/healthz", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "ok" {
		t.Fatalf("got %d %q", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("X-Request-ID") == "" {
		t.Error("missing X-Request-ID header")
	}
}

func TestReadyz(t *testing.T) {
	if rec := do(newTestHandler(nil), "GET", "/readyz", nil); rec.Code != http.StatusOK {
		t.Fatalf("healthy db: got %d", rec.Code)
	}
	if rec := do(newTestHandler(errors.New("down")), "GET", "/readyz", nil); rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("broken db: got %d", rec.Code)
	}
}

func TestHomeRendersLayout(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
	body := rec.Body.String()
	for _, want := range []string{"<!doctype html>", "/static/js/htmx.min.js", landing.Brand, "/static/js/landing/main.js"} {
		if !strings.Contains(strings.ToLower(body), strings.ToLower(want)) {
			t.Errorf("body should contain %q", want)
		}
	}
	if rec.Header().Get("Content-Security-Policy") == "" {
		t.Error("missing security headers")
	}
}

func TestUnknownPathIs404(t *testing.T) {
	for _, path := range []string{"/nope", "/favicon.ico", "/NO_PE", "/a/b/c/d", "/nope/find", "/nope/services/1"} {
		if rec := do(newTestHandler(nil), "GET", path, nil); rec.Code != http.StatusNotFound {
			t.Errorf("%s: got %d", path, rec.Code)
		}
	}
}

func TestCrossSitePostBlocked(t *testing.T) {
	rec := do(newTestHandler(nil), "POST", "/", map[string]string{"Sec-Fetch-Site": "cross-site"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("got %d, want 403", rec.Code)
	}
}

func TestPanicBecomes500(t *testing.T) {
	h := chain(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic("boom") }),
		requestID(slog.New(slog.NewTextHandler(io.Discard, nil))), recoverPanic)
	if rec := do(h, "GET", "/", nil); rec.Code != http.StatusInternalServerError {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestStaticFilesServed(t *testing.T) {
	rec := do(newTestHandler(nil), "GET", "/static/js/app.js", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("got %d", rec.Code)
	}
}
