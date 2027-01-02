package server

import (
	"cmp"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	businesses "bookingapp/internal/business"
	"bookingapp/internal/i18n"
	"bookingapp/internal/platform/money"
	"bookingapp/internal/store"
	"bookingapp/web/components"
	"bookingapp/web/components/landing"
	"bookingapp/web/components/owner"
	"bookingapp/web/components/public"
)

// What search engines are told. Only the homepage, the pages of real
// businesses and their services are meant to be found; every other page says
// "noindex" by itself (components.DocOptions.Index). Nothing is offered to
// them before the site has its own domain (Config.OwnDomain): a page that is
// known at a temporary address is hard to move.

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

// robots: GET /robots.txt
func (s *Server) robots(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	if !s.Config.OwnDomain { // they may look, and read "noindex" on every page
		fmt.Fprint(w, "User-agent: *\nAllow: /\n")
		return
	}
	// Each day, person and time has an address of its own. Reading them all
	// would only keep the site busy.
	fmt.Fprintf(w, "User-agent: *\nDisallow: /*/services/*/book\nDisallow: /*?*date=\nDisallow: /*?*with=\n\nSitemap: %s\n",
		s.Config.BaseURL.JoinPath("sitemap.xml"))
}

type sitemapURL struct {
	Loc     string `xml:"loc"`
	LastMod string `xml:"lastmod,omitempty"`
}

// sitemap: GET /sitemap.xml
func (s *Server) sitemap(w http.ResponseWriter, r *http.Request) {
	if !s.Config.OwnDomain {
		s.notFound(w, r)
		return
	}
	rows, err := s.Queries.ListPublicServices(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	set := struct {
		XMLName xml.Name     `xml:"urlset"`
		NS      string       `xml:"xmlns,attr"`
		URLs    []sitemapURL `xml:"url"`
	}{NS: "http://www.sitemaps.org/schemas/sitemap/0.9"}
	add := func(changed time.Time, path ...string) {
		for _, l := range []i18n.Lang{i18n.English, i18n.Bangla} {
			u := sitemapURL{Loc: components.InLanguage(s.Config.BaseURL.JoinPath(path...).String(), l)}
			if !changed.IsZero() {
				u.LastMod = changed.UTC().Format(dateFormat)
			}
			set.URLs = append(set.URLs, u)
		}
	}
	add(time.Time{}, "/")
	var last int64
	for _, row := range rows {
		if !s.open(row.Provider) {
			continue
		}
		if row.Provider.ID != last {
			last = row.Provider.ID
			add(row.Provider.UpdatedAt, row.Provider.Slug)
		}
		add(row.ServiceUpdatedAt, row.Provider.Slug, "services", fmt.Sprint(row.ServiceID))
	}
	w.Header().Set("Content-Type", "application/xml; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	fmt.Fprint(w, xml.Header)
	_ = xml.NewEncoder(w).Encode(set)
}

// listed reports that a business may be found in search engines. The demo
// businesses have no account: nobody can visit them.
func (s *Server) listed(p store.Provider) bool { return s.Config.OwnDomain && p.AccountID != nil }

// schema is structured data, https://schema.org: the same facts as on the
// page, in a form search engines read.
type schema = map[string]any

// schemaTypes is the closest type for a kind of business. They all are kinds
// of LocalBusiness, which is the word for the rest.
var schemaTypes = map[string]string{
	"barber": "HairSalon", "beauty": "BeautySalon", "spa": "DaySpa",
	"doctor": "MedicalClinic", "dentist": "Dentist", "physio": "MedicalClinic",
	"turf": "SportsActivityLocation", "cricket": "SportsActivityLocation", "badminton": "SportsActivityLocation",
	"swimming": "SportsActivityLocation", "yoga": "SportsActivityLocation", "gym": "ExerciseGym",
	"consultant": "ProfessionalService",
}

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

// businessTitle is how a business is called in search results.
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
		Index: s.listed(b.Provider) && len(services) > 0, Title: businessTitle(b),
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
	if m.Index {
		m.Data = s.businessSchema(b, m, services)
	}
	return m
}

func (s *Server) businessSchema(b business, m public.Meta, services []public.ServiceInfo) schema {
	d := schema{
		"@context": "https://schema.org", "@type": cmp.Or(schemaTypes[b.BusinessType], "LocalBusiness"), "@id": m.URL + "#business",
		"name": b.Name, "url": m.URL, "telephone": b.Phone,
	}
	for key, v := range map[string]string{"description": oneLine(b.About), "image": m.Image, "logo": m.Image, "email": b.Email, "hasMap": b.view.Map} {
		if v != "" {
			d[key] = v
		}
	}
	if b.Address != "" {
		address := schema{"@type": "PostalAddress", "streetAddress": oneLine(b.Address)}
		if country := businesses.Country(b.Timezone); country != "" {
			address["addressCountry"] = country
		}
		d["address"] = address
	}
	if b.MapLat != nil && b.MapLng != nil {
		d["geo"] = schema{"@type": "GeoCoordinates", "latitude": *b.MapLat, "longitude": *b.MapLng}
	}
	var same []string
	for _, link := range []string{b.Website, b.Facebook, b.Instagram} {
		if link != "" {
			same = append(same, link)
		}
	}
	if same != nil {
		d["sameAs"] = same
	}
	var offers []schema
	for _, svc := range services {
		offers = append(offers, s.offer(b, svc))
	}
	d["makesOffer"] = offers
	return d
}

func (s *Server) offer(b business, svc public.ServiceInfo) schema {
	item := schema{"@type": "Service", "name": svc.Name, "url": s.Config.BaseURL.JoinPath(svc.URL).String()}
	if text := oneLine(svc.Description); text != "" {
		item["description"] = text
	}
	return schema{"@type": "Offer", "price": cmp.Or(money.Input(svc.PriceMinor, b.Currency), "0"), "priceCurrency": b.Currency, "itemOffered": item}
}

func (s *Server) serviceMeta(b business, svc public.ServiceInfo) public.Meta {
	m := public.Meta{
		URL: s.Config.BaseURL.JoinPath(svc.URL).String(), Image: s.picture(b), Index: s.listed(b.Provider),
		Title: b.lang.F("%s at %s: book online", svc.Name, b.Name),
		Description: shorten(cmp.Or(oneLine(svc.Description),
			b.lang.F("%s at %s: %s, %s. See the free times and book in under a minute, no account needed.", svc.Name, whereabouts(b), svc.Duration, svc.Price))),
	}
	if !m.Index {
		return m
	}
	shop := s.Config.BaseURL.JoinPath(b.Slug).String()
	offer := s.offer(b, svc)
	item := offer["itemOffered"].(schema)
	delete(offer, "itemOffered")
	item["offers"] = offer
	item["provider"] = schema{"@type": cmp.Or(schemaTypes[b.BusinessType], "LocalBusiness"), "@id": shop + "#business", "name": b.Name, "url": shop}
	m.Data = schema{"@context": "https://schema.org", "@graph": []schema{item, {
		"@type": "BreadcrumbList", "itemListElement": []schema{
			{"@type": "ListItem", "position": 1, "name": b.Name, "item": shop},
			{"@type": "ListItem", "position": 2, "name": svc.Name, "item": m.URL},
		},
	}}}
	return m
}

// picture is the logo's full address.
func (s *Server) picture(b business) string {
	if b.view.Logo == "" {
		return ""
	}
	return s.Config.BaseURL.Scheme + "://" + s.Config.BaseURL.Host + b.view.Logo
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// shorten cuts a description after a whole word. Search engines show about
// 160 letters.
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
