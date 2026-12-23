package server

import (
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"bookingapp/internal/platform/clock"
)

// limiter allows max tries per key in each window. It lives in memory: the
// app runs as one process, and a restart forgetting the counts is fine.
type limiter struct {
	clock  clock.Clock
	max    int
	window time.Duration

	mu    sync.Mutex
	tries map[string]tries
}

type tries struct {
	n     int
	until time.Time
}

func newLimiter(clk clock.Clock, max int, window time.Duration) *limiter {
	return &limiter{clock: clk, max: max, window: window, tries: map[string]tries{}}
}

// take counts one try and reports whether it is allowed.
func (l *limiter) take(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := l.clock.Now()
	if len(l.tries) > 10_000 { // keep memory bounded: drop what has expired
		for k, t := range l.tries {
			if !now.Before(t.until) {
				delete(l.tries, k)
			}
		}
	}
	t := l.tries[key]
	if !now.Before(t.until) {
		t = tries{until: now.Add(l.window)}
	}
	if t.n >= l.max {
		return false
	}
	t.n++
	l.tries[key] = t
	return true
}

// refund gives a try back, so only failed tries count.
func (l *limiter) refund(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if t, ok := l.tries[key]; ok && t.n > 0 {
		t.n--
		l.tries[key] = t
	}
}

// clientIP is the visitor's address. In production the app is only reachable
// through the host's proxy, which puts it in X-Forwarded-For. A visitor can
// fake that header, so never rely on this alone.
func (s *Server) clientIP(r *http.Request) string {
	if s.Config.IsProd() {
		first, _, _ := strings.Cut(r.Header.Get("X-Forwarded-For"), ",")
		if ip := net.ParseIP(strings.TrimSpace(first)); ip != nil {
			return ip.String()
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
