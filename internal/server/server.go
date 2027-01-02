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
	"bookingapp/internal/billing"
	"bookingapp/internal/booking"
	businesses "bookingapp/internal/business"
	"bookingapp/internal/notify"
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
	Billing  *billing.Service      // nil: nobody pays
	Push     *notify.Subscriptions // nil: web push is off
}

// Server is the HTTP application.
type Server struct {
	Deps
	// Failed "Find my booking" tries.
	findByPhone, findByIP *limiter
	// Failed logins, and all sign-ups.
	loginByEmail, loginByIP, signupByIP *limiter
	// All tries. Phones of one mobile network often share one address, so the
	// limits per address are wide; the ones per phone number are not.
	bookByPhone, bookByIP, changeByIP, pushByIP, resetByIP *limiter
	// Secret links that don't exist.
	badLinkByIP *limiter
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
		bookByPhone:  newLimiter(d.Clock, 10, 15*time.Minute),
		bookByIP:     newLimiter(d.Clock, 60, 15*time.Minute),
		changeByIP:   newLimiter(d.Clock, 60, 15*time.Minute),
		pushByIP:     newLimiter(d.Clock, 120, 15*time.Minute),
		resetByIP:    newLimiter(d.Clock, 10, 15*time.Minute),
		badLinkByIP:  newLimiter(d.Clock, 30, 15*time.Minute),
	}

	mux := http.NewServeMux()

	// Probes: outside the timeout and logging noise is fine.
	mux.HandleFunc("GET /healthz", s.healthz)
	mux.HandleFunc("GET /readyz", s.readyz)

	mux.Handle("GET /static/", staticHandler(web.Static, d.Config.IsProd()))

	mux.HandleFunc("GET /sw.js", s.serviceWorker)

	mux.HandleFunc("GET /robots.txt", s.robots)
	mux.HandleFunc("GET /sitemap.xml", s.sitemap)

	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("GET /blog", s.blog)
	mux.HandleFunc("GET /blog/{article}", s.article)
	mux.HandleFunc("GET /privacy", s.privacyPage)
	mux.HandleFunc("GET /terms", s.termsPage)
	mux.HandleFunc("POST /language", s.setLanguage)

	// The owner's side. internal/business reserves these first path parts, so
	// no business can take one as its link.
	mux.HandleFunc("GET /signup", s.guest(s.signupPage))
	mux.HandleFunc("POST /signup", s.guest(s.signup))
	mux.HandleFunc("GET /login", s.guest(s.loginPage))
	mux.HandleFunc("POST /login", s.guest(s.login))
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("GET /account", s.loggedIn(s.accountPage))
	mux.HandleFunc("POST /account/password", s.loggedIn(s.changePassword))
	mux.HandleFunc("POST /account/profile", s.loggedIn(s.saveProfile))
	mux.HandleFunc("POST /account/devices", s.loggedIn(s.logOutOthers))
	mux.HandleFunc("POST /account/email", s.loggedIn(s.changeEmail))
	mux.HandleFunc("POST /account/confirm", s.loggedIn(s.resendConfirmation))
	mux.HandleFunc("POST /account/push", s.ownerOf(s.ownerFollows))
	mux.HandleFunc("GET /verify/{token}", s.verifyPage)
	mux.HandleFunc("POST /verify/{token}", s.verify)
	mux.HandleFunc("GET /reset", s.resetRequestPage)
	mux.HandleFunc("POST /reset", s.requestReset)
	mux.HandleFunc("GET /reset/{token}", s.newPasswordPage)
	mux.HandleFunc("POST /reset/{token}", s.newPassword)
	mux.HandleFunc("GET /setup", s.loggedIn(s.setupPage))
	mux.HandleFunc("POST /setup", s.loggedIn(s.setup))
	mux.HandleFunc("GET /setup/link", s.loggedIn(s.checkLink))
	mux.HandleFunc("GET /setup/waiting", s.loggedIn(s.waiting))
	mux.HandleFunc("GET /businesses", s.ownerOf(s.businessesPage))
	mux.HandleFunc("GET /businesses/new", s.loggedIn(s.addBusinessPage))
	mux.HandleFunc("POST /businesses/new", s.loggedIn(s.addBusiness))
	mux.HandleFunc("GET /business/subscription", s.ownerOf(s.subscriptionPage))
	mux.HandleFunc("POST /business/subscription", s.ownerOf(s.paySubscription))
	mux.HandleFunc("GET /dashboard", s.ownerOf(s.dashboard))
	mux.HandleFunc("GET /dashboard/bell", s.ownerOf(s.bell))
	mux.HandleFunc("GET /dashboard/news", s.ownerOf(s.newsPage))
	mux.HandleFunc("POST /dashboard/news", s.ownerOf(s.readNews))
	mux.HandleFunc("GET /calendar", s.ownerOf(s.monthPage))
	mux.HandleFunc("POST /calendar", s.ownerOf(s.switchDay))
	mux.HandleFunc("POST /calendar/hours", s.ownerOf(s.dayHours))
	mux.HandleFunc("POST /calendar/copy", s.ownerOf(s.copyDay))
	mux.HandleFunc("GET /bookings", s.ownerOf(s.weekPage))
	mux.HandleFunc("GET /bookings/new", s.ownerOf(s.whileOpen(s.addBookingPage)))
	mux.HandleFunc("POST /bookings/new", s.ownerOf(s.whileOpen(s.addBooking)))
	mux.HandleFunc("GET /bookings/export.csv", s.ownerOf(s.exportBookings))
	mux.HandleFunc("GET /bookings/reminders", s.ownerOf(s.remindersPage))
	mux.HandleFunc("GET /bookings/calls", s.ownerOf(s.callsPage))
	mux.HandleFunc("POST /bookings/check-in", s.ownerOf(s.checkIn))
	mux.HandleFunc("GET /bookings/cancel-day", s.ownerOf(s.cancelDayPage))
	mux.HandleFunc("POST /bookings/cancel-day", s.ownerOf(s.cancelDay))
	mux.HandleFunc("GET /bookings/session/{slot}/cancel", s.ownerOf(s.cancelSessionPage))
	mux.HandleFunc("POST /bookings/session/{slot}/cancel", s.ownerOf(s.cancelSession))
	mux.HandleFunc("GET /bookings/{booking}", s.ownerOf(s.bookingPage))
	mux.HandleFunc("GET /bookings/{booking}/move", s.ownerOf(s.moveBookingPage))
	mux.HandleFunc("POST /bookings/{booking}/move", s.ownerOf(s.moveBooking))
	mux.HandleFunc("POST /bookings/{booking}/{action}", s.ownerOf(s.bookingAction))
	mux.HandleFunc("GET /share", s.ownerOf(s.sharePage))
	mux.HandleFunc("GET /share/logo", s.ownerOf(s.qrLogo))
	mux.HandleFunc("GET /share/qr.png", s.ownerOf(s.qrPicture))
	mux.HandleFunc("POST /share/together", s.ownerOf(s.saveTogether))
	mux.HandleFunc("GET /share/poster", s.ownerOf(s.posterPage))
	mux.HandleFunc("GET /more", s.ownerOf(s.morePage))
	mux.HandleFunc("GET /business", s.ownerOf(s.businessDetails))
	mux.HandleFunc("POST /business", s.ownerOf(s.saveBusiness))
	mux.HandleFunc(logoRoute, s.ownerOf(s.saveLogo))
	mux.HandleFunc("POST /business/logo/remove", s.ownerOf(s.removeLogo))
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
	mux.HandleFunc("GET /people/join", s.ownerOf(s.joinPage))
	mux.HandleFunc("POST /people/join", s.ownerOf(s.joinPlaces))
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
	mux.HandleFunc("POST /b/{token}/push", s.customerFollows)

	// Business pages. A separate mux, because ServeMux refuses /{slug}/find
	// next to /static/ (neither is more specific). Fixed paths above win.
	pages := http.NewServeMux()
	pages.HandleFunc("GET /", s.notFound)
	pages.HandleFunc("GET /{slug}", s.businessPage)
	pages.HandleFunc("GET /{slug}/logo", s.logo)
	pages.HandleFunc("GET /{slug}/services/{service}", s.servicePage)
	pages.HandleFunc("GET /{slug}/services/{service}/book", s.bookPage)
	pages.HandleFunc("POST /{slug}/services/{service}/book", s.book)
	pages.HandleFunc("GET /{slug}/find", s.findPage)
	pages.HandleFunc("POST /{slug}/find", s.find)
	pages.HandleFunc("POST /{slug}/my-bookings", s.myBookings)
	mux.Handle("/", pages)

	return chain(mux,
		requestID(d.Logger),
		s.canonicalHost,
		s.language,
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
