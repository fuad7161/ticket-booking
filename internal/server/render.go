package server

import (
	"bytes"
	"net/http"

	"github.com/a-h/templ"
)

// render writes a templ component with the given status.
//
// It renders into a buffer first, so a template error becomes a clean 500
// instead of a half-written page.
//
// HTMX note: htmx does not swap 4xx/5xx responses by default. Error
// partials for forms should use status 422 and the htmx-config in the base
// layout, which allows swapping 422 responses.
func (s *Server) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	var buf bytes.Buffer
	if err := c.Render(r.Context(), &buf); err != nil {
		Logger(r.Context()).Error("render failed", "error", err)
		http.Error(w, "Something went wrong on our side. Please try again.", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = buf.WriteTo(w)
}
