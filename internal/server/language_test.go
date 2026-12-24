package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

func TestLanguage(t *testing.T) {
	s := newSite(t)
	s.want(s.get("/"), 200, `lang="en"`, "Log in", "Sign up", `href="/login"`, `href="/signup"`)

	visit := func(path, browser, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		r.Header.Set("Accept-Language", browser)
		if cookie != "" {
			r.AddCookie(&http.Cookie{Name: langCookie, Value: cookie})
		}
		w := httptest.NewRecorder()
		s.h.ServeHTTP(w, r)
		return w
	}
	const bn, en = "bn-BD,bn;q=0.9,en;q=0.8", "en-GB,en;q=0.9"
	s.want(visit("/login", bn, ""), 200, `lang="bn"`, "পাসওয়ার্ড", "bn.js")
	s.want(visit("/login", bn, "en"), 200, `lang="en"`, "Password") // the choice wins
	s.want(visit("/login", en, "bn"), 200, `lang="bn"`)
	s.want(visit("/login", en, "xx"), 200, `lang="en"`)

	svc := s.p.Service(t, haircut())
	s.p.Slot(t, svc, s.at(0, 0))
	s.want(visit(s.serviceURL(svc), en, "bn"), 200, "বুধবার, ৪ মার্চ ২০২৬", "সকাল ১০:০০", "৳৩০০", "৩০ মিনিট", "ঢাকা সময়")
	s.want(visit("/nothing/here", en, "bn"), 404, "পেজটি পাওয়া যায়নি")
}

func TestSetLanguage(t *testing.T) {
	s := newSite(t)
	for to, want := range map[string]string{
		"/signup?a=1": "/signup?a=1", "": "/", "https://evil.example/": "/", "//evil.example": "/", `/\evil.example`: "/", "javascript:alert(1)": "/",
	} {
		w := s.send("POST", "/language", url.Values{"lang": {"bn"}, "to": {to}}, false)
		s.want(w, http.StatusSeeOther)
		if got := w.Header().Get("Location"); got != want {
			t.Errorf("to %q goes to %q, want %q", to, got, want)
		}
		if c := w.Result().Cookies(); len(c) != 1 || c[0].Name != langCookie || c[0].Value != "bn" || !c[0].HttpOnly {
			t.Errorf("cookies = %v", c)
		}
	}
	if c := s.send("POST", "/language", url.Values{"lang": {"xx"}}, false).Result().Cookies(); len(c) != 0 {
		t.Errorf("an unknown language set %v", c)
	}
}
