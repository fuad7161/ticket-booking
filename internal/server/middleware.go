package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"
)

type ctxKey int

const loggerKey ctxKey = iota

// Logger returns the request-scoped logger (it carries the request ID).
func Logger(ctx context.Context) *slog.Logger {
	if l, ok := ctx.Value(loggerKey).(*slog.Logger); ok {
		return l
	}
	return slog.Default()
}

// requestID gives every request an ID, returns it in X-Request-ID, and
// attaches a logger that includes it.
func requestID(base *slog.Logger) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			id := newRequestID()
			w.Header().Set("X-Request-ID", id)
			l := base.With("request_id", id)
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), loggerKey, l)))
		})
	}
}

func newRequestID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// statusRecorder captures the response status for the access log.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }

func accessLog(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		level := slog.LevelInfo
		if rec.status >= 500 {
			level = slog.LevelError
		}
		Logger(r.Context()).Log(r.Context(), level, "request",
			"method", r.Method,
			"path", logPath(r.URL.Path),
			"status", rec.status,
			"duration_ms", time.Since(start).Milliseconds(),
			"htmx", r.Header.Get("HX-Request") == "true",
		)
	})
}

// logPath hides the secret part of links: whoever has it can change the
// booking or the account, so it must not end up in the logs.
func logPath(p string) string {
	for _, prefix := range []string{"/b/", "/reset/", "/verify/"} {
		rest, ok := strings.CutPrefix(p, prefix)
		if !ok {
			continue
		}
		if _, after, found := strings.Cut(rest, "/"); found {
			return prefix + "***/" + after
		}
		return prefix + "***"
	}
	return p
}

// recoverPanic turns a panic into a 500 response and logs the stack trace,
// so one broken request never takes the server down.
func recoverPanic(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				Logger(r.Context()).Error("panic", "error", v, "stack", string(debug.Stack()))
				w.Header().Set("Connection", "close")
				http.Error(w, lang(r).T(oops), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Content-Security-Policy", contentPolicy(""))
		next.ServeHTTP(w, r)
	})
}

// contentPolicy lets pages use only our own files, and pictures from one more
// place if given.
func contentPolicy(pictures string) string {
	return "default-src 'self'; img-src 'self' data:" + pictures + "; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'self'; form-action 'self'"
}

// allowMap is for the page where an owner chooses their spot (map.js). The
// pictures of the map are OpenStreetMap's, free for light use, so no page for
// customers shows them.
func allowMap(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", contentPolicy(" https://tile.openstreetmap.org"))
}

// csrf blocks cross-site state-changing requests (POST, PUT, DELETE...)
// using the browser's Sec-Fetch-Site / Origin headers (Go 1.25+).
func csrf(next http.Handler) http.Handler {
	cop := http.NewCrossOriginProtection()
	cop.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		Logger(r.Context()).Warn("cross-origin request blocked", "origin", r.Header.Get("Origin"))
		http.Error(w, lang(r).T("This request was blocked for your safety. Please reload the page and try again."), http.StatusForbidden)
	}))
	return cop.Handler(next)
}

func timeout(d time.Duration) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.TimeoutHandler(next, d, "The server took too long to respond. Please try again.")
	}
}

// chain applies middleware so the first one listed is the outermost.
func chain(h http.Handler, mw ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mw) - 1; i >= 0; i-- {
		h = mw[i](h)
	}
	return h
}
