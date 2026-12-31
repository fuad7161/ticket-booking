package server

import (
	"errors"
	"io"
	"net/http"
	"strings"

	businesses "bookingapp/internal/business"
	"bookingapp/internal/store"
	"bookingapp/web/components/owner"
)

// The business's logo: the owner sends a picture, everyone can see it.

const logoRoute = "POST /business/logo"

// logoURL changes with the picture, so browsers can keep each one for good.
func logoURL(p store.Provider) string {
	if p.Logo == "" {
		return ""
	}
	return "/" + p.Slug + "/logo?v=" + p.Logo
}

// logo: GET /{slug}/logo?v=1f2e3d
func (s *Server) logo(w http.ResponseWriter, r *http.Request) {
	l, err := s.Queries.GetLogo(r.Context(), strings.ToLower(r.PathValue("slug")))
	if isNoRows(err) {
		s.notFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	cache := "public, max-age=300"
	if r.URL.Query().Get("v") == l.Version {
		cache = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("Content-Type", l.ContentType)
	_, _ = w.Write(l.Picture)
}

// saveLogo: POST /business/logo
func (s *Server) saveLogo(w http.ResponseWriter, r *http.Request, o owned) {
	var file []byte
	f, _, err := r.FormFile("logo")
	if err == nil {
		defer f.Close()
		file, err = io.ReadAll(f)
	}
	if err != nil && !errors.Is(err, http.ErrMissingFile) && !errors.Is(err, http.ErrNotMultipart) {
		s.fail(w, r, err)
		return
	}
	s.logoSaved(w, r, o, s.Business.SetLogo(r.Context(), o.ID, file))
}

// removeLogo: POST /business/logo/remove
func (s *Server) removeLogo(w http.ResponseWriter, r *http.Request, o owned) {
	s.logoSaved(w, r, o, s.Business.RemoveLogo(r.Context(), o.ID))
}

// logoSaved answers with the logo's part of the page only, so what the owner
// typed in the other fields stays.
func (s *Server) logoSaved(w http.ResponseWriter, r *http.Request, o owned, err error) {
	var invalid businesses.Invalid
	if errors.As(err, &invalid) {
		f := o.savedForm(s)
		f.Errors = invalid.In(o.lang)
		s.formError(w, r, owner.LogoForm(f), owner.BusinessPage(f))
		return
	}
	if err != nil {
		s.ownerError(w, r, err)
		return
	}
	if !isHTMX(r) {
		redirect(w, r, "/business?saved")
		return
	}
	p, err := s.Queries.GetProvider(r.Context(), o.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	o.Provider, o.view.Logo = p, logoURL(p)
	f := o.savedForm(s)
	f.Saved = true
	s.render(w, r, http.StatusOK, owner.LogoSaved(f))
}
