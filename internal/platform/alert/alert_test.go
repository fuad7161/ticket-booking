package alert

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestAlerts(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = append(got, string(b))
	}))
	defer srv.Close()
	h, flush := New(slog.NewTextHandler(io.Discard, nil), srv.URL, "book.example")
	log := slog.New(h)
	log.Info("fine")
	req := log.With("request_id", "r1")
	req.Error("request failed", "error", "db down", "phone", "+8801711")
	req.Error("request failed", "error", "db down again") // the same problem: quiet
	log.Error("request", "status", 500)                   // the access log's copy
	log.Error("panic", "error", "boom")
	flush()
	if len(got) != 2 || !strings.Contains(got[0], "db down") || !strings.Contains(got[0], "r1") || strings.Contains(got[0], "8801711") || !strings.Contains(got[1], "boom") {
		t.Errorf("alerts %q", got)
	}
}
