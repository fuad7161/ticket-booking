package server

import (
	"cmp"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"bookingapp/internal/i18n"
	"bookingapp/web/articles"
	"bookingapp/web/components"
	"bookingapp/web/components/landing"
	"bookingapp/web/components/owner"
	"bookingapp/web/components/public"
)

// What search engines are told. Only the site's own pages (ownPages) are meant
// to be found. The pages of businesses are not: their customers come by a link
// or a QR code, and being on Google is the owner's choice, not ours. Every
// page says "noindex" by itself (components.Meta.Index). Nothing is offered
// before the site has its own domain (Config.OwnDomain): a page that is known
// at a temporary address is hard to move.

// ownPages are the pages in the sitemap, each in both languages.
func ownPages() []string {
	pages := []string{"/", "/blog"}
	for _, a := range articles.All(i18n.English) {
		pages = append(pages, a.Path())
	}
	return pages
}

// canonicalHost sends visitors who come by an old address, or with "www.", to
// the site's own one. Forms still work where they were opened, and the probes
// answer everywhere.
func (s *Server) canonicalHost(next http.Handler) http.Handler {
	if !s.Config.OwnDomain {
		return next
	}
	base := s.Config.BaseURL
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked := (&url.URL{Host: r.Host}).Hostname()
		if strings.EqualFold(asked, base.Hostname()) || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
			next.ServeHTTP(w, r)
			return
		}
		switch r.URL.Path {
		case "/healthz", "/readyz", "/sw.js":
			next.ServeHTTP(w, r)
			return
		}
		// An hour, so a domain set by mistake doesn't stick in browsers.
		w.Header().Set("Cache-Control", "public, max-age=3600")
		http.Redirect(w, r, base.Scheme+"://"+base.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
	})
}

// robots: GET /robots.txt. Nothing is closed here: a page has to be read for
// its "noindex" to be seen.
func (s *Server) robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	fmt.Fprint(w, "User-agent: *\nAllow: /\n")
	if s.Config.OwnDomain {
		fmt.Fprintf(w, "\nSitemap: %s\n", s.Config.BaseURL.JoinPath("sitemap.xml"))
	}
}

type sitemapURL struct {
	Loc string `xml:"loc"`
}

// sitemap: GET /sitemap.xml
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	if !s.Config.OwnDomain {
		s.notFound(w, r)
		return
	}
	set := struct {
		XMLName xml.Name     `xml:"urlset"`
		NS      string       `xml:"xmlns,attr"`
		URLs    []sitemapURL `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	for _, path := range ownPages() {
		for _, l := range []i18n.Lang{i18n.English, i18n.Bangla} {
			set.URLs = append(set.URLs, sitemapURL{components.InLanguage(s.Config.BaseURL.JoinPath(path).String(), l)})
		}
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(set)
}

// schema is structured data, https://schema.org: the same facts as on the
// page, in a form search engines read.
type schema = map[string]any

func (s *Server) homeMeta(l i18n.Lang) public.Meta {
	home := s.Config.BaseURL.JoinPath("/").String()
	return public.Meta{
		URL: home, Index: s.Config.OwnDomain, Image: s.Config.BaseURL.JoinPath("static/share.png").String(), WideImage: true,
		Data: schema{"@context": "https://schema.org", "@graph": []schema{
			{"@type": "WebSite", "@id": home + "#site", "name": landing.Brand, "url": home, "inLanguage": []string{"en", "bn"}, "publisher": schema{"@id": home + "#us"}},
			{"@type": "Organization", "@id": home + "#us", "name": landing.Brand, "url": home, "logo": s.Config.BaseURL.JoinPath("static/icon-512.png").String(),
				"description": l.T("Online booking for small businesses")},
		}},
	}
}

func (s *Server) blogMeta(l i18n.Lang) public.Meta {
	m := s.homeMeta(l)
	m.URL, m.Data = s.Config.BaseURL.JoinPath("blog").String(), nil
	m.Title = l.F("Blog: taking bookings and giving serials | %s", landing.Brand)
	m.Description = l.T("Short guides on online booking and serials for salons, doctors' chambers, turfs and classes.")
	return m
}

func (s *Server) articleMeta(a articles.Article, l i18n.Lang) public.Meta {
	m := s.homeMeta(l)
	us := schema{"@type": "Organization", "@id": m.URL + "#us", "name": landing.Brand, "url": m.URL}
	m.URL, m.Title, m.Description = s.Config.BaseURL.JoinPath(a.Path()).String(), a.Title, a.Description
	m.Data = schema{
		"@context": "https://schema.org", "@type": "BlogPosting", "headline": a.Title, "description": a.Description, "image": m.Image,
		"datePublished": a.Date.Format(dateFormat), "inLanguage": string(l), "mainEntityOfPage": components.InLanguage(m.URL, l),
		"author": us, "publisher": us,
	}
	return m
}

// businessTitle is how a business is called when its link is shared.
func businessTitle(b business) string {
	kind := ""
	if b.BusinessType != "other" {
		kind = owner.WordsFor(b.lang, b.BusinessType).Title
	}
	if kind == "" || strings.Contains(strings.ToLower(b.Name), strings.ToLower(kind)) {
		return b.lang.F("%s: book online", b.Name)
	}
	return b.lang.F("%s, %s: book online", b.Name, kind)
}

// whereabouts is "Goal Box, House 12, Road 7".
func whereabouts(b business) string {
	if address := oneLine(b.Address); address != "" {
		return b.Name + ", " + address
	}
	return b.Name
}

func (s *Server) businessMeta(b business, services []public.ServiceInfo) public.Meta {
	m := public.Meta{
		URL: s.Config.BaseURL.JoinPath(b.Slug).String(), Image: s.picture(b),
		Title: businessTitle(b),
	}
	switch about := oneLine(b.About); {
	case about != "":
		m.Description = shorten(about)
	case len(services) > 0:
		var names []string
		for _, svc := range services[:min(3, len(services))] {
			names = append(names, svc.Name)
		}
		m.Description = shorten(b.lang.F("Book %s online at %s. See the free times and book in under a minute, no account needed.", strings.Join(names, ", "), whereabouts(b)))
	default:
		m.Description = b.lang.T("Book online in under a minute. No account needed.")
	}
	return m
}

func (s *Server) serviceMeta(b business, svc public.ServiceInfo) public.Meta {
	return public.Meta{
		URL: s.Config.BaseURL.JoinPath(svc.URL).String(), Image: s.picture(b),
		Title: b.lang.F("%s at %s: book online", svc.Name, b.Name),
		Description: shorten(cmp.Or(oneLine(svc.Description),
			b.lang.F("%s at %s: %s, %s. See the free times and book in under a minute, no account needed.", svc.Name, whereabouts(b), svc.Duration, svc.Price))),
	}
}

// picture is the logo's full address.
func (s *Server) picture(b business) string {
	if b.view.Logo == "" {
		return ""
	}
	return s.Config.BaseURL.Scheme + "://" + s.Config.BaseURL.Host + b.view.Logo
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// shorten cuts a description after a whole word.
func shorten(text string) string {
	const most = 200
	r := []rune(text)
	if len(r) <= most {
		return text
	}
	cut := string(r[:most])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,.;:-–—।") + "…"
}
