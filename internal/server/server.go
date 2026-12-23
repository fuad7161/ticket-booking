// Package server holds the HTTP layer: routes, handlers and middleware.
// Handlers stay thin: they parse input, call a domain package
// (booking, schedule, auth, notify) and render a templ component.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"bookingapp/internal/booking"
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
	Config   config.Config
	Logger   *slog.Logger
	Clock    clock.Clock
	DB       Pinger
	Queries  store.Querier
	Bookings *booking.Engine
}

// Server is the HTTP application.
type Server struct {
	Deps
	// Failed "Find my booking" tries.
	findByPhone, findByIP *limiter
}

// New builds the HTTP handler with all routes and middleware.
func New(d Deps) http.Handler {
	s := &Server{
		Deps:        d,
		findByPhone: newLimiter(d.Clock, 10, 15*time.Minute),
		findByIP:    newLimiter(d.Clock, 30, 15*time.Minute),
	}

	mux := http.NewServeMux()

	// Probes: outside the timeout and logging noise is fine.
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)

	mux.Handle("GET /static/", staticHandler(web.Static, d.Config.IsProd()))

	mux.HandleFunc("GET /{$}", s.home)

	// A customer's booking, behind its secret link. A business link is at
	// least 3 letters, so /b/ can't clash with one.
	mux.HandleFunc("GET /b/{token}", s.managePage)
	mux.HandleFunc("GET /b/{token}/calendar.ics", s.calendar)
	mux.HandleFunc("POST /b/{token}/cancel", s.cancel)
	mux.HandleFunc("GET /b/{token}/move", s.movePage)
	mux.HandleFunc("POST /b/{token}/move", s.move)

	// Business pages. A separate mux, because ServeMux refuses /{slug}/find
	// next to /static/ (neither is more specific). Fixed paths above win, so
	// M4 must not let a business use one as its link.
	pages := http.NewServeMux()
	pages.HandleFunc("GET /", s.notFound)
	pages.HandleFunc("GET /{slug}", s.businessPage)
	pages.HandleFunc("GET /{slug}/services/{service}", s.servicePage)
	pages.HandleFunc("GET /{slug}/services/{service}/book", s.bookPage)
	pages.HandleFunc("POST /{slug}/services/{service}/book", s.book)
	pages.HandleFunc("GET /{slug}/find", s.findPage)
	pages.HandleFunc("POST /{slug}/find", s.find)
	pages.HandleFunc("POST /{slug}/my-bookings", s.myBookings)
	mux.Handle("/", pages)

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
