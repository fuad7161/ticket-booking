package server

import (
	"bytes"
	"errors"
	"net/http"

	"github.com/a-h/templ"

	businesses "bookingapp/internal/business"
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
		http.Error(w, lang(r).T(oops), http.StatusInternalServerError)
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
	if r.MultipartForm != nil { // already read
		return true
	}
	parse, limit := r.ParseForm, int64(maxFormBytes)
	if r.Pattern == logoRoute { // the only form with a file
		limit = businesses.MaxLogoBytes + maxFormBytes
		parse = func() error { return r.ParseMultipartForm(limit) } // all in memory
	}
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	if err := parse(); err != nil && !errors.Is(err, http.ErrNotMultipart) {
		var tooBig *http.MaxBytesError
		if r.Pattern == logoRoute && errors.As(err, &tooBig) {
			s.message(w, r, http.StatusRequestEntityTooLarge, "Nothing was changed", "That picture is too big. Choose a smaller one.")
			return false
		}
		http.Error(w, lang(r).T("We couldn't read that form. Please reload the page and try again."), http.StatusBadRequest)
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
	s.message(w, r, http.StatusInternalServerError, "Something went wrong", oops)
}

// message is a plain-text toast for HTMX, or a small page. It translates
// its texts.
func (s *Server) message(w http.ResponseWriter, r *http.Request, status int, title, text string) {
	title, text = lang(r).T(title), lang(r).T(text)
	if isHTMX(r) {
		http.Error(w, text, status)
		return
	}
	s.render(w, r, status, public.MessagePage(title, text))
}
