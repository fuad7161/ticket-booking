package server

import (
	"net/http"
	"net/url"
	"strings"

	"bookingapp/internal/i18n"
)

// The language of the pages: the visitor's own choice, kept in a cookie, or
// else the one in the address (?lang=bn, which is how search engines find the
// Bangla pages), or else what their browser asks for.

const langCookie = "lang"

// oops is shown for every error that isn't the visitor's doing.
const oops = "Something went wrong on our side. Please try again."

func lang(r *http.Request) i18n.Lang { return i18n.From(r.Context()) }

func (s *Server) language(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/static/") {
			next.ServeHTTP(w, r)
			return
		}
		l, chosen := i18n.English, false
		if c, err := r.Cookie(langCookie); err == nil {
			l, chosen = i18n.Parse(c.Value)
		}
		if !chosen && r.Method == http.MethodGet {
			if l, chosen = i18n.Parse(r.URL.Query().Get("lang")); chosen {
				s.keepLanguage(w, l) // the next pages are in it too
			}
		}
		if !chosen {
			l = i18n.FromBrowser(r.Header.Get("Accept-Language"))
		}
		w.Header().Add("Vary", "Cookie, Accept-Language")
		w.Header().Set("Content-Language", string(l))
		ctx := i18n.WithPage(i18n.With(r.Context(), l), pageAddress(r))
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// pageAddress is where the language switch leads back to. A form that failed
// is shown at an address without a page of its own, so there it is the page
// the form was on.
func pageAddress(r *http.Request) string {
	if r.Method == http.MethodGet {
		return r.URL.RequestURI()
	}
	if u, err := url.Parse(r.Referer()); err == nil && u.Host == r.Host {
		return u.RequestURI()
	}
	return "/"
}

// setLanguage: POST /language
func (s *Server) setLanguage(w http.ResponseWriter, r *http.Request) {
	if !s.parseForm(w, r) {
		return
	}
	if l, ok := i18n.Parse(r.PostForm.Get("lang")); ok {
		s.keepLanguage(w, l)
	}
	redirect(w, r, localPath(r.PostForm.Get("to")))
}

func (s *Server) keepLanguage(w http.ResponseWriter, l i18n.Lang) {
	http.SetCookie(w, &http.Cookie{
		Name: langCookie, Value: string(l), Path: "/", MaxAge: 365 * 24 * 3600,
		HttpOnly: true, Secure: s.Config.IsProd(), SameSite: http.SameSiteLaxMode,
	})
}

// localPath keeps redirects on this site.
func localPath(to string) string {
	u, err := url.Parse(to)
	if err != nil || u.Scheme != "" || u.Host != "" || !strings.HasPrefix(to, "/") || strings.HasPrefix(to, "//") || strings.ContainsAny(to, "\\\r\n") {
		return "/"
	}
	return to
}
