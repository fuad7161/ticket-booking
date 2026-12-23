// Package server holds the HTTP layer: routes, handlers and middleware.
// Handlers stay thin: they parse input, call a domain package
// (booking, schedule, auth, notify) and render a templ component.
package server

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"bookingapp/internal/auth"
	"bookingapp/internal/booking"
	businesses "bookingapp/internal/business"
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
	Auth     *auth.Service
	Business *businesses.Service
}

// Server is the HTTP application.
type Server struct {
	Deps
	// Failed "Find my booking" tries.
	findByPhone, findByIP *limiter
	// Failed logins, and all sign-ups.
	loginByEmail, loginByIP, signupByIP *limiter
}

// New builds the HTTP handler with all routes and middleware.
func New(d Deps) http.Handler {
	s := &Server{
		Deps:         d,
		findByPhone:  newLimiter(d.Clock, 10, 15*time.Minute),
		findByIP:     newLimiter(d.Clock, 30, 15*time.Minute),
		loginByEmail: newLimiter(d.Clock, 10, 15*time.Minute),
		loginByIP:    newLimiter(d.Clock, 30, 15*time.Minute),
		signupByIP:   newLimiter(d.Clock, 20, 15*time.Minute),
	}

	mux := http.NewServeMux()

	// Probes: outside the timeout and logging noise is fine.
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)

	mux.Handle("GET /static/", staticHandler(web.Static, d.Config.IsProd()))

	mux.HandleFunc("GET /{$}", s.home)

	// The owner's side. internal/business reserves these first path parts, so
	// no business can take one as its link.
	mux.HandleFunc("GET /signup", s.guest(s.signupPage))
	mux.HandleFunc("POST /signup", s.guest(s.signup))
	mux.HandleFunc("GET /login", s.guest(s.loginPage))
	mux.HandleFunc("POST /login", s.guest(s.login))
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /account", s.loggedIn(s.accountPage))
	mux.HandleFunc("POST /account/password", s.loggedIn(s.changePassword))
	mux.HandleFunc("GET /setup", s.loggedIn(s.setupPage))
	mux.HandleFunc("POST /setup", s.loggedIn(s.setup))
	mux.HandleFunc("GET /dashboard", s.ownerOf(s.dashboard))
	mux.HandleFunc("GET /share", s.ownerOf(s.sharePage))
	mux.HandleFunc("GET /share/poster", s.ownerOf(s.posterPage))
	mux.HandleFunc("GET /business", s.ownerOf(s.businessDetails))
	mux.HandleFunc("POST /business", s.ownerOf(s.saveBusiness))
	mux.HandleFunc("GET /services", s.ownerOf(s.servicesPage))
	mux.HandleFunc("GET /services/new", s.ownerOf(s.newServicePage))
	mux.HandleFunc("POST /services/new", s.ownerOf(s.saveService))
	mux.HandleFunc("GET /services/{service}", s.ownerOf(s.editServicePage))
	mux.HandleFunc("POST /services/{service}", s.ownerOf(s.saveService))
	mux.HandleFunc("POST /services/{service}/archive", s.ownerOf(s.archiveService))
	mux.HandleFunc("GET /services/{service}/hours", s.ownerOf(s.hoursPage))
	mux.HandleFunc("POST /services/{service}/hours", s.ownerOf(s.saveHours))
	mux.HandleFunc("POST /services/{service}/sessions", s.ownerOf(s.addSession))
	mux.HandleFunc("POST /services/{service}/sessions/{slot}/remove", s.ownerOf(s.removeSession))
	mux.HandleFunc("GET /people", s.ownerOf(s.peoplePage))
	mux.HandleFunc("POST /people", s.ownerOf(s.addPerson))
	mux.HandleFunc("POST /people/{person}", s.ownerOf(s.renamePerson))
	mux.HandleFunc("POST /people/{person}/archive", s.ownerOf(s.archivePerson))
	mux.HandleFunc("GET /time-off", s.ownerOf(s.timeOffPage))
	mux.HandleFunc("POST /time-off", s.ownerOf(s.addTimeOff))
	mux.HandleFunc("POST /time-off/{id}/remove", s.ownerOf(s.removeTimeOff))

	// A customer's booking, behind its secret link. A business link is at
	// least 3 letters, so /b/ can't clash with one.
	mux.HandleFunc("GET /b/{token}", s.managePage)
	mux.HandleFunc("GET /b/{token}/calendar.ics", s.calendar)
	mux.HandleFunc("POST /b/{token}/cancel", s.cancel)
	mux.HandleFunc("GET /b/{token}/move", s.movePage)
	mux.HandleFunc("POST /b/{token}/move", s.move)

	// Business pages. A separate mux, because ServeMux refuses /{slug}/find
	// next to /static/ (neither is more specific). Fixed paths above win.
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
