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

	businesses "bookingapp/internal/business"
	"bookingapp/web/components/owner"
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
	v := &visitor{site: s}
	v.goesTo(v.do("POST", "/signup", creds("a@example.com", "a long password")), "/setup")
	form := about("Karim's </script> Cuts", "karims-cuts")
	form.Set("type", "barber")
	v.goesTo(v.do("POST", "/setup", form), "/services/new")

	// Nothing to book yet: not worth finding.
	s.want(s.get("/karims-cuts"), 200, `name="robots" content="noindex"`)
	svc := v.newService(service("one", "Haircut"))
	if _, err := s.db.Exec(t.Context(), `UPDATE providers SET address = E'House 12,\nRoad 7', facebook = 'https://facebook.com/karim', map_lat = 23.8, map_lng = 90.4 WHERE slug = 'karims-cuts'`); err != nil {
		t.Fatal(err)
	}

	body := s.want(s.get("/karims-cuts"), 200,
		`<link rel="canonical" href="https://book.example/karims-cuts">`,
		`hreflang="bn" href="https://book.example/karims-cuts?lang=bn"`, `hreflang="x-default" href="https://book.example/karims-cuts"`,
		"Barber shop: book online</title>", "Book Haircut online at Karim", "House 12, Road 7")
	s.wantNot(body, "noindex")
	d := s.data(body)
	if d["@type"] != "HairSalon" || d["name"] != "Karim's </script> Cuts" || d["url"] != "https://book.example/karims-cuts" {
		t.Errorf("business: %v", d)
	}
	if a := d["address"].(map[string]any); a["streetAddress"] != "House 12, Road 7" || a["addressCountry"] != "BD" {
		t.Errorf("address: %v", a)
	}
	offer := d["makesOffer"].([]any)[0].(map[string]any)
	if offer["price"] != "500" || offer["priceCurrency"] != "BDT" {
		t.Errorf("offer: %v", offer)
	}

	// A service, whichever day is open on it.
	page := "/karims-cuts" + svc
	body = s.want(s.get(page+"?date=2026-03-04&with=1"), 200, `<link rel="canonical" href="https://book.example`+page+`">`, "Haircut at Karim", ": 1 hr, BDT 500")
	if kind := s.data(body)["@graph"].([]any)[1].(map[string]any)["@type"]; kind != "BreadcrumbList" {
		t.Errorf("second: %v", kind)
	}

	// The homepage, and pages that are nobody's business.
	s.data(s.want(s.get("/"), 200, `<link rel="canonical" href="https://book.example/">`, `content="https://book.example/static/share.png"`))
	for _, path := range []string{"/login", "/signup", "/karims-cuts/find", "/nothing-here", "/privacy"} {
		if body := s.get(path).Body.String(); !strings.Contains(body, `content="noindex"`) || strings.Contains(body, "canonical") {
			t.Errorf("%s can be found", path)
		}
	}
	// The test's own business has no account, like the demo ones.
	s.want(s.get("/"+s.p.Provider.Slug), 200, `content="noindex"`)

	w := s.get("/sitemap.xml")
	body = s.want(w, 200, "<loc>https://book.example/</loc>", "<loc>https://book.example/karims-cuts</loc>", "<loc>https://book.example"+page+"?lang=bn</loc>")
	s.wantNot(body, s.p.Provider.Slug+"<", "/login")
	var set struct {
		URLs []struct {
			Loc string `xml:"loc"`
		} `xml:"url"`
	}
	if err := xml.Unmarshal([]byte(body), &set); err != nil || len(set.URLs) != 6 {
		t.Errorf("%d addresses, %v", len(set.URLs), err)
	}
	s.want(s.get("/robots.txt"), 200, "Sitemap: https://book.example/sitemap.xml", "Disallow: /*?*date=")

	// What is gone or not confirmed isn't listed.
	for _, change := range []string{
		`UPDATE accounts SET confirmed_at = NULL`, `UPDATE accounts SET confirmed_at = now(), disabled_at = now()`,
		`UPDATE accounts SET disabled_at = NULL; UPDATE services SET archived_at = now()`,
	} {
		if _, err := s.db.Exec(t.Context(), change); err != nil {
			t.Fatal(err)
		}
		s.wantNot(s.want(s.get("/sitemap.xml"), 200), "karims-cuts")
	}
}

// At a temporary address nothing is offered to search engines.
func TestNotFoundBeforeTheDomain(t *testing.T) {
	s := newSite(t)
	v, p := s.owner("a@example.com", "Karim")
	svc := v.newService(service("one", "Haircut"))
	for _, path := range []string{"/", "/" + p.Slug, "/" + p.Slug + svc} {
		s.wantNot(s.want(s.get(path), 200, `name="robots" content="noindex"`, `property="og:url"`), "canonical")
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

func TestSchemaTypes(t *testing.T) {
	known := map[string]bool{}
	for _, b := range businesses.Types {
		known[b.ID] = true
	}
	for id := range schemaTypes {
		if !known[id] || owner.WordsFor("en", id).Title == "" {
			t.Errorf("no such kind of business: %s", id)
		}
	}
}
