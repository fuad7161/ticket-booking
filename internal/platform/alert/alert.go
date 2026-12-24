// Package alert sends the log's errors to a chat webhook (Slack, Discord and
// compatible), so someone hears about a problem without reading logs.
package alert

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"sync"
	"time"
)

// quiet is how long the same message is not repeated.
const quiet = 10 * time.Minute

// Handler passes every record on, and also posts errors to the webhook. Only
// the message, the error text and the request ID leave the server.
type Handler struct {
	slog.Handler
	*sender
	requestID string
}

type sender struct {
	url, site string
	client    *http.Client
	queue     chan string
	mu        sync.Mutex
	last      map[string]time.Time
}

// New wraps next. Close stops it after sending what is waiting.
func New(next slog.Handler, url, site string) (h *Handler, close func()) {
	s := &sender{url: url, site: site, client: &http.Client{Timeout: 5 * time.Second}, queue: make(chan string, 20), last: map[string]time.Time{}}
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer func() { done <- struct{}{} }()
		for {
			select {
			case text := <-s.queue:
				s.post(text)
			case <-stop:
				for {
					select {
					case text := <-s.queue:
						s.post(text)
					default:
						return
					}
				}
			}
		}
	}()
	return &Handler{Handler: next, sender: s}, func() {
		stop <- struct{}{}
		select {
		case <-done:
		case <-time.After(6 * time.Second):
		}
	}
}

func (h *Handler) Handle(ctx context.Context, r slog.Record) error {
	if r.Level >= slog.LevelError && r.Message != "request" { // the access log repeats what was logged
		detail, id := "", h.requestID
		r.Attrs(func(a slog.Attr) bool {
			switch a.Key {
			case "error", "err", "problem":
				detail = a.Value.String()
			case "request_id":
				id = a.Value.String()
			}
			return true
		})
		h.send(r.Message, detail, id)
	}
	return h.Handler.Handle(ctx, r)
}

func (h *Handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := &Handler{Handler: h.Handler.WithAttrs(attrs), sender: h.sender, requestID: h.requestID}
	for _, a := range attrs {
		if a.Key == "request_id" {
			out.requestID = a.Value.String()
		}
	}
	return out
}

func (h *Handler) WithGroup(name string) slog.Handler {
	return &Handler{Handler: h.Handler.WithGroup(name), sender: h.sender, requestID: h.requestID}
}

// send never blocks a request: when the queue is full the alert is dropped
// (the log still has it).
func (s *sender) send(message, detail, requestID string) {
	now := time.Now()
	s.mu.Lock()
	if now.Sub(s.last[message]) < quiet {
		s.mu.Unlock()
		return
	}
	if len(s.last) > 500 {
		clear(s.last)
	}
	s.last[message] = now
	s.mu.Unlock()
	text := s.site + ": " + message
	if detail != "" {
		if len(detail) > 500 {
			detail = detail[:500]
		}
		text += "\n" + detail
	}
	if requestID != "" {
		text += "\nrequest " + requestID
	}
	select {
	case s.queue <- text:
	default:
	}
}

func (s *sender) post(text string) {
	body, _ := json.Marshal(map[string]string{"text": text, "content": text}) // Slack, Discord
	res, err := s.client.Post(s.url, "application/json", bytes.NewReader(body))
	if err == nil {
		res.Body.Close()
	}
}
