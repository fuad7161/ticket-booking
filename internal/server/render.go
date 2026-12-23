package server

import (
	"bytes"
	"net/http"

	"github.com/a-h/templ"

	"bookingapp/web/components/public"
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

func isHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true" && r.Header.Get("HX-History-Restore-Request") != "true"
}

// noStore keeps a page out of every cache: it is personal, or it shows free
// times that change, and one URL may answer with a page or a partial.
func noStore(w http.ResponseWriter) { w.Header().Set("Cache-Control", "no-store") }

// redirect sends the browser to another page, also from an HTMX request
// (which would otherwise load that page into the form's place).
func redirect(w http.ResponseWriter, r *http.Request, path string) {
	if isHTMX(r) {
		w.Header().Set("HX-Redirect", path)
		w.WriteHeader(http.StatusOK)
		return
	}
	http.Redirect(w, r, path, http.StatusSeeOther)
}

// formError answers an invalid form with 422: the partial for HTMX, or the
// whole page without JavaScript.
func (s *Server) formError(w http.ResponseWriter, r *http.Request, partial, page templ.Component) {
	if isHTMX(r) {
		page = partial
	}
	s.render(w, r, http.StatusUnprocessableEntity, page)
}

// parseForm reads a small form body. On failure it has already written the
// response.
func (s *Server) parseForm(w http.ResponseWriter, r *http.Request) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxFormBytes)
	if err := r.ParseForm(); err != nil {
		http.Error(w, "We couldn't read that form. Please reload the page and try again.", http.StatusBadRequest)
		return false
	}
	return true
}

func (s *Server) notFound(w http.ResponseWriter, r *http.Request) {
	s.message(w, r, http.StatusNotFound, "Page not found",
		"This link doesn't lead anywhere. Check it for typos, or ask the business for a new one.")
}

// fail logs an unexpected error and shows a short apology.
func (s *Server) fail(w http.ResponseWriter, r *http.Request, err error) {
	Logger(r.Context()).Error("request failed", "error", err)
	s.message(w, r, http.StatusInternalServerError, "Something went wrong",
		"Something went wrong on our side. Please try again.")
}

// message is a plain-text toast for HTMX, or a small page.
func (s *Server) message(w http.ResponseWriter, r *http.Request, status int, title, text string) {
	if isHTMX(r) {
		http.Error(w, text, status)
		return
	}
	s.render(w, r, status, public.MessagePage(title, text))
}
