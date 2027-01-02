package server

import (
	"context"
	"io/fs"
	"net/http"
	"strings"
	"time"

	"bookingapp/web"
	"bookingapp/web/articles"
	"bookingapp/web/components/landing"
)

// healthz says the process is up. It does not touch the database, so a slow
// database doesn't make the platform restart a healthy process.
func (s *Server) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	_, _ = w.Write([]byte("ok"))
}

// readyz says the app can serve traffic: the database answers a real query.
func (s *Server) readyz(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
	defer cancel()

	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	if err := s.DB.Ping(ctx); err != nil {
		Logger(ctx).Error("readyz: ping failed", "error", err)
		http.Error(w, "database unavailable", http.StatusServiceUnavailable)
		return
	}
	if _, err := s.Queries.Ping(ctx); err != nil {
		Logger(ctx).Error("readyz: query failed", "error", err)
		http.Error(w, "database query failed", http.StatusServiceUnavailable)
		return
	}
	_, _ = w.Write([]byte("ready"))
}

func (s *Server) home(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, landing.Page(s.homeMeta(lang(r)), s.member(r), s.monthly(lang(r)), articles.All(lang(r))))
}

// member: the visitor seems to be logged in. Only for what a page shows.
func (s *Server) member(r *http.Request) bool { return s.Auth != nil && s.sessionToken(r) != "" }

// blog: GET /blog
func (s *Server) blog(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, landing.BlogPage(s.blogMeta(lang(r)), s.member(r), articles.All(lang(r))))
}

// article: GET /blog/{article}
func (s *Server) article(w http.ResponseWriter, r *http.Request) {
	a, ok := articles.Find(lang(r), r.PathValue("article"))
	if !ok {
		s.notFound(w, r)
		return
	}
	var others []articles.Article
	for _, o := range articles.All(lang(r)) {
		if o.Slug != a.Slug && len(others) < 4 {
			others = append(others, o)
		}
	}
	s.render(w, r, http.StatusOK, landing.ArticlePage(s.articleMeta(a, lang(r)), s.member(r), a, others))
}

// serviceWorker is served from the top, because a service worker only covers
// pages below its own address. It must never be cached for long.
func (s *Server) serviceWorker(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeFileFS(w, r, web.Static, "static/js/sw.js")
}

func staticHandler(fsys fs.FS, prod bool) http.Handler {
	files := http.FileServerFS(fsys)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if prod {
			w.Header().Set("Cache-Control", "public, max-age=3600")
		} else {
			w.Header().Set("Cache-Control", "no-cache")
		}
		if strings.HasSuffix(r.URL.Path, ".webmanifest") {
			w.Header().Set("Content-Type", "application/manifest+json") // not in every system's list
		}
		files.ServeHTTP(w, r)
	})
}
