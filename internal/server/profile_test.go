package server

import (
	"bytes"
	"image"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	businesses "bookingapp/internal/business"
)

func (v *visitor) upload(file []byte, htmx bool, fields ...string) *httptest.ResponseRecorder {
	v.t.Helper()
	var body bytes.Buffer
	form := multipart.NewWriter(&body)
	for i := 0; i < len(fields); i += 2 {
		_ = form.WriteField(fields[i], fields[i+1])
	}
	part, _ := form.CreateFormFile("logo", "logo.png")
	_, _ = part.Write(file)
	_ = form.Close()
	r := httptest.NewRequest("POST", "/business/logo", &body)
	r.Header.Set("Content-Type", form.FormDataContentType())
	if htmx {
		r.Header.Set("HX-Request", "true")
	}
	if v.cookie != nil {
		r.AddCookie(v.cookie)
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, r)
	return w
}

func TestLogoUpload(t *testing.T) {
	s := newSite(t)
	o, p := s.owner("a@example.com", "Logo Shop")
	var file bytes.Buffer
	_ = png.Encode(&file, image.NewGray(image.Rect(0, 0, 300, 300)))

	s.want(o.do("GET", "/business", nil), 200, "Add your logo")
	if w := s.get("/" + p.Slug + "/logo"); w.Code != 404 {
		t.Errorf("no logo yet: %d", w.Code)
	}
	body := s.want(o.upload(file.Bytes(), true), 200, `id="logo-form"`, `id="side-brand"`, `hx-swap-oob="true"`, "Saved.")
	s.wantNot(body, "<html")
	src := regexp.MustCompile(`/logo-shop/logo\?v=[0-9a-f]{16}`).FindString(body)
	if src == "" {
		t.Fatal("no address of the logo")
	}
	w := s.get(src)
	if _, err := png.Decode(w.Body); err != nil || w.Header().Get("Content-Type") != "image/png" || w.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("got %v %v", err, w.Header())
	}
	if c := s.get("/" + p.Slug + "/logo?v=old").Header().Get("Cache-Control"); c != "public, max-age=300" {
		t.Errorf("an old address is kept: %q", c)
	}
	s.want(s.get("/"+p.Slug), 200, src, `property="og:image" content="https://book.example`+src)
	for _, path := range []string{"/dashboard", "/share/poster", "/account", "/more"} {
		if w := o.do("GET", path, nil); w.Code == 200 {
			s.want(w, 200, src)
		}
	}

	s.want(o.upload([]byte("nope"), true), 422, "PNG or JPG", `aria-invalid="true"`)
	s.want(o.upload([]byte("nope"), false), 422, "PNG or JPG", "<html")
	s.want(o.upload(nil, false), 422, "Choose a picture first")
	s.want(o.upload(make([]byte, businesses.MaxLogoBytes+1<<20), true), http.StatusRequestEntityTooLarge, "too big")
	s.want(o.upload(file.Bytes(), false, "open_business", "999"), http.StatusConflict)
	o.goesTo(o.upload(file.Bytes(), false), "/business?saved")
	stranger := &visitor{site: s}
	stranger.goesTo(stranger.upload(file.Bytes(), false), "/login")

	// The other forms still take only small bodies.
	big := url.Values{"name": {"X"}, "phone": {"01711-000010"}, "about": {string(bytes.Repeat([]byte("a"), maxFormBytes))}}
	s.want(o.do("POST", "/business", big), 400)

	o.goesTo(o.do("POST", "/business/logo/remove", nil), "/business?saved")
	s.wantNot(s.want(s.get("/"+p.Slug), 200), src)
}

func TestBusinessInfo(t *testing.T) {
	s := newSite(t)
	o, p := s.owner("a@example.com", "Info Shop")
	s.wantNot(s.want(s.get("/"+p.Slug), 200), "About Info Shop")
	form := url.Values{
		"name": {"Info Shop"}, "phone": {"01711-000010"}, "whatsapp": {"01711-000011"}, "email": {"hi@info.example"},
		"about": {"Best <b>cuts</b>"}, "address": {"House 1, Road 2"}, "directions": {"Next to the pharmacy"},
		"visit_note": {"Come early"}, "website": {"info.example"}, "facebook": {"infoshop"},
	}
	o.goesTo(o.do("POST", "/business", form), "/business?saved")
	body := s.want(s.get("/"+p.Slug), 200, "About Info Shop", "Best &lt;b&gt;cuts", "Next to the pharmacy", "Come early", "wa.me/8801711000011",
		"mailto:hi@info.example", "https://info.example", "https://www.facebook.com/infoshop", "maps/search/?api=1&amp;query=House+1%2C+Road+2")
	s.wantNot(body, "<b>cuts")
	s.want(o.do("GET", "/business", nil), 200, "House 1, Road 2", `value="https://info.example"`)
	form.Set("website", "javascript:alert(1)")
	form.Set("address", "Kept as typed")
	form.Set("tab", "location") // the tab with the problem opens instead
	s.want(o.do("POST", "/business", form), 422, "web address", "Kept as typed", `value="contact" class="sr-only" checked`, "tab-bad")
	form.Set("website", "")
	o.goesTo(o.do("POST", "/business", form), "/business?saved&tab=location")
	s.want(o.do("GET", "/business?saved&tab=location", nil), 200, `value="location" class="sr-only" checked`)
	s.want(o.do("GET", "/business?tab=nonsense", nil), 200, `value="profile" class="sr-only" checked`)
}

func TestMapPin(t *testing.T) {
	s := newSite(t)
	o, p := s.owner("a@example.com", "Pin Shop")
	form := url.Values{"name": {"Pin Shop"}, "phone": {"01711-000010"}, "address": {"Road 2"}, "map_pin": {"23.7806,90.4193"}, "tab": {"location"}}
	o.goesTo(o.do("POST", "/business", form), "/business?saved&tab=location")
	s.want(s.get("/"+p.Slug), 200, "maps/dir/?api=1&amp;destination=23.7806%2C90.4193", "Get directions")
	s.want(o.do("GET", "/business", nil), 200, `value="23.7806,90.4193"`, `data-saved="23.7806,90.4193"`, `data-start="23.8103,90.4125"`)
	form.Set("map_pin", `1,2"><script>`)
	s.want(o.do("POST", "/business", form), 422, "on the map again", `value="location" class="sr-only" checked`)

	// Only the owner's page may load the map.
	const tiles = "https://tile.openstreetmap.org"
	for _, rec := range []*httptest.ResponseRecorder{o.do("GET", "/business", nil), o.do("POST", "/business", form)} {
		if !strings.Contains(rec.Header().Get("Content-Security-Policy"), "img-src 'self' data: "+tiles+";") {
			t.Error("the map is blocked")
		}
	}
	for _, path := range []string{"/" + p.Slug, "/"} {
		if strings.Contains(s.get(path).Header().Get("Content-Security-Policy"), tiles) {
			t.Errorf("%s may load the map", path)
		}
	}
}

func TestAccountProfile(t *testing.T) {
	s := newSite(t)
	o, p := s.owner("a@example.com", "Shop")
	o.goesTo(o.do("POST", "/account/profile", url.Values{"name": {" Rahim  Uddin "}, "phone": {"01711-000077"}}), "/account?saved")
	s.want(o.do("GET", "/account", nil), 200, `value="Rahim Uddin"`, "1711-000077", "this device only")
	s.want(o.do("POST", "/account/profile", url.Values{"name": {"R"}, "phone": {"12"}}), 422, "phone number like", `value="12"`)
	s.wantNot(s.want(s.get("/"+p.Slug), 200), "Rahim Uddin", "000077") // private

	other := &visitor{site: s}
	other.do("POST", "/login", creds("a@example.com", "long enough"))
	s.want(o.do("GET", "/account", nil), 200, "Logged in on 2 devices")
	o.goesTo(o.do("POST", "/account/devices", nil), "/account?others")
	other.goesTo(other.do("GET", "/account", nil), "/login?next=%2Faccount")
	s.want(o.do("GET", "/account?others", nil), 200, "Every other device was logged out")

	fresh := &visitor{site: s} // works before setup too
	fresh.do("POST", "/signup", creds("b@example.com", "long enough"))
	fresh.goesTo(fresh.do("POST", "/account/profile", url.Values{"name": {"B"}, "phone": {""}}), "/account?saved")
}
