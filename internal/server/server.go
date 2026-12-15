// Package server holds the HTTP layer: routes, handlers and middleware.
// Handlers stay thin: they parse input, call a domain package
// (booking, schedule, auth, notify) and render a templ component.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/config"
	"bookingapp/internal/store"
	"bookingapp/web"
)

// Pinger checks that the database is reachable.
type Pinger interface {
	Ping(ctx context.Context) error
}

// Deps are everything the HTTP layer needs.
type Deps struct {
	Config  config.Config
	Logger  *slog.Logger
	Clock   clock.Clock
	DB      Pinger
	Queries store.Querier
}

// Server is the HTTP application.
type Server struct {
	Deps
}

// New builds the HTTP handler with all routes and middleware.
func New(d Deps) http.Handler {
	s := &Server{Deps: d}

	mux := http.NewServeMux()

	// Probes: outside the timeout and logging noise is fine.
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)

	mux.Handle("GET /static/", staticHandler(web.Static, d.Config.IsProd()))

	mux.HandleFunc("GET /{$}", s.home)

	return chain(mux,
		requestID(d.Logger),
		accessLog,
		recoverPanic,
		securityHeaders,
		csrf,
		timeout(d.Config.RequestTimeout),
	)
}

// NewHTTPServer wraps the handler with safe server timeouts.
func NewHTTPServer(addr string, h http.Handler) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
}
