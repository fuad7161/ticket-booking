package server

import (
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
)

// ownDomain is the site at its real address, https://book.example.
func (s *site) ownDomain() {
	s.deps.Config.OwnDomain = true
	h := New(s.deps)
	s.h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host == "example.com" { // httptest's own
			r.Host = "book.example"
		}
		h.ServeHTTP(w, r)
	})
}

func (s *site) visit(target string, header ...string) *httptest.ResponseRecorder {
	s.t.Helper()
	r := httptest.NewRequest("GET", target, nil)
	for i := 0; i < len(header); i += 2 {
		r.Header.Set(header[i], header[i+1])
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

var dataBlock = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)

func (s *site) data(body string) map[string]any {
	s.t.Helper()
	m := dataBlock.FindAllStringSubmatch(body, -1)
	if len(m) != 1 {
		s.t.Fatalf("%d blocks of structured data, want 1", len(m))
	}
	out := map[string]any{}
	if err := json.Unmarshal([]byte(m[0][1]), &out); err != nil {
		s.t.Fatal(err, m[0][1])
	}
	return out
}

func TestSearchEngines(t *testing.T) {
	s := newSite(t)
	s.ownDomain()
	v, p := s.owner("a@example.com", "Karim's </title> Cuts")
	svc := v.newService(service("one", "Haircut"))
	if _, err := s.db.Exec(t.Context(), `UPDATE providers SET address = E'House 12,\nRoad 7' WHERE id = $1`, p.ID); err != nil {
		t.Fatal(err)
	}

	// The site's own page.
	body := s.want(s.get("/"), 200, `<link rel="canonical" href="https://book.example/">`,
		`hreflang="bn" href="https://book.example/?lang=bn"`, `hreflang="x-default" href="https://book.example/"`, `content="https://book.example/static/share.png"`)
	s.wantNot(body, "noindex")
	if graph := s.data(body)["@graph"].([]any); len(graph) != 2 {
		t.Errorf("data: %v", graph)
	}

	// Everything else stays out, real businesses too.
	for _, path := range []string{"/" + p.Slug, "/" + p.Slug + svc, "/" + p.Slug + "/find", "/" + s.p.Provider.Slug, "/login", "/signup", "/privacy", "/nothing-here"} {
		if body := s.get(path).Body.String(); !strings.Contains(body, `content="noindex, nofollow"`) || strings.Contains(body, "canonical") || strings.Contains(body, "ld+json") {
			t.Errorf("%s can be found", path)
		}
	}
	// A shared link still shows what it is.
	s.want(s.get("/"+p.Slug), 200, `property="og:url" content="https://book.example/`+p.Slug+`"`, "Book Haircut online at Karim", "House 12, Road 7")
	s.want(s.get("/"+p.Slug+svc), 200, `property="og:title" content="Haircut at Karim`, ": 1 hr, BDT 500")

	var set struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(s.want(s.get("/sitemap.xml"), 200)), &set); err != nil || len(set.URLs) != 8 ||
		set.URLs[0].Loc != "https://book.example/" || set.URLs[1].Loc != "https://book.example/?lang=bn" || set.URLs[7].Loc != "https://book.example/blog/turf-booking?lang=bn" {
		t.Errorf("sitemap: %v, %v", set.URLs, err)
	}
	// Nothing may be closed: "noindex" has to be read to work.
	s.wantNot(s.want(s.get("/robots.txt"), 200, "Sitemap: https://book.example/sitemap.xml"), "Disallow")
}

func TestBlog(t *testing.T) {
	s := newSite(t)
	s.ownDomain()
	s.want(s.get("/"), 200, `href="/blog"`, `href="/blog/turf-booking"`)
	s.wantNot(s.want(s.get("/blog"), 200, `<link rel="canonical" href="https://book.example/blog">`, `href="/blog/turf-booking"`, `href="/blog/online-booking-guide"`), "noindex")

	body := s.want(s.get("/blog/turf-booking"), 200, `<link rel="canonical" href="https://book.example/blog/turf-booking">`, "<strong>real ground</strong>", `<a href="/signup">Create a page for your turf</a>`, "2 January 2027")
	s.wantNot(body, "noindex")
	if d := s.data(body); d["@type"] != "BlogPosting" || d["datePublished"] != "2027-01-02" || d["inLanguage"] != "en" {
		t.Errorf("data: %v", d)
	}
	body = s.want(s.get("/blog/turf-booking?lang=bn"), 200, `<html lang="bn">`, `<link rel="canonical" href="https://book.example/blog/turf-booking?lang=bn">`, "ডাবল বুকিং", "২ জানুয়ারি")
	if d := s.data(body); d["inLanguage"] != "bn" {
		t.Errorf("data: %v", d)
	}
	s.want(s.get("/blog/nothing"), 404, "noindex")
}

// At a temporary address nothing is offered to search engines.
func TestNotFoundBeforeTheDomain(t *testing.T) {
	s := newSite(t)
	v, p := s.owner("a@example.com", "Karim")
	svc := v.newService(service("one", "Haircut"))
	for _, path := range []string{"/", "/" + p.Slug, "/" + p.Slug + svc} {
		s.wantNot(s.want(s.get(path), 200, `name="robots" content="noindex, nofollow"`, `property="og:url"`), "canonical")
	}
	s.want(s.get("/sitemap.xml"), 404)
	s.wantNot(s.want(s.get("/robots.txt"), 200, "Allow: /"), "Sitemap")
	if w := s.visit("https://old.example/" + p.Slug); w.Code != 200 {
		t.Errorf("sent away: %d", w.Code)
	}
}

func TestOldAddress(t *testing.T) {
	s := newSite(t)
	s.ownDomain()
	for from, to := range map[string]string{
		"https://app.onrender.com/goal-box?lang=bn": "https://book.example/goal-box?lang=bn",
		"https://www.book.example/":                 "https://book.example/",
		"https://app.onrender.com//evil.example/":   "https://book.example//evil.example/",
	} {
		if w := s.visit(from); w.Code != http.StatusMovedPermanently || w.Header().Get("Location") != to {
			t.Errorf("%s: %d to %q, want %q", from, w.Code, w.Header().Get("Location"), to)
		}
	}
	for _, stay := range []string{"https://app.onrender.com/healthz", "https://app.onrender.com/readyz", "https://app.onrender.com/sw.js", "https://BOOK.example:443/"} {
		if w := s.visit(stay); w.Code != 200 {
			t.Errorf("%s: %d", stay, w.Code)
		}
	}
	// A form that was open during the change isn't lost.
	r := httptest.NewRequest("POST", "https://app.onrender.com/language", strings.NewReader(url.Values{"lang": {"bn"}, "to": {"/"}}.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != "/" {
		t.Errorf("form: %d to %q", w.Code, w.Header().Get("Location"))
	}
}

func TestLanguageInAddress(t *testing.T) {
	s := newSite(t)
	s.ownDomain()
	w := s.visit("https://book.example/?lang=bn", "Accept-Language", "en-US")
	s.want(w, 200, `<html lang="bn">`, `<link rel="canonical" href="https://book.example/?lang=bn">`)
	if c := w.Header().Get("Set-Cookie"); !strings.HasPrefix(c, "lang=bn") {
		t.Errorf("cookie %q", c)
	}
	// What the visitor chose before is stronger, so the switch works there too.
	w = s.visit("https://book.example/?lang=bn", "Cookie", "lang=en")
	s.want(w, 200, `<html lang="en">`, `<link rel="canonical" href="https://book.example/">`)
	if c := w.Header().Get("Set-Cookie"); c != "" {
		t.Errorf("cookie %q", c)
	}
	s.want(s.visit("https://book.example/?lang=xx", "Accept-Language", "bn-BD"), 200, `<html lang="bn">`)
	s.want(s.visit("https://book.example/?lang=xx", "Cookie", "lang=zz"), 200, `<html lang="en">`)
}

func TestShorten(t *testing.T) {
	long := strings.Repeat("একটি কথা ", 60)
	got := []rune(shorten(oneLine(long)))
	if len(got) > 201 || got[len(got)-1] != '…' || shorten("short") != "short" {
		t.Errorf("%d letters: %s", len(got), string(got))
	}
}
