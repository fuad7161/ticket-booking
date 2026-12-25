package server

import (
	"bytes"
	"image/png"
	"net/url"
	"strings"
	"testing"
)

// D-Box has football and badminton as two businesses; another owner also
// wants to be called D-Box, and has football too.
func TestOneQRForEverything(t *testing.T) {
	s := newPaidSite(t)
	v, dbox := s.owner("dbox@example.com", "DBox")
	v.newService(service("one", "Football"))
	s.wantNot(s.want(v.do("GET", "/share?new", nil), 200), "One QR code for all") // only one business

	form := about("DBox Badminton", "")
	form.Set("type", "badminton")
	v.goesTo(v.do("POST", "/businesses/new", form), "/business/subscription?new")
	v.newService(service("one", "Badminton court"))
	s.wantNot(s.want(s.get("/dbox"), 200, "Football"), "Badminton") // not paid for yet
	v.do("POST", "/business/subscription", payment("DBOX123456"))
	shuttle := s.business("dbox-badminton")
	s.confirmLast(shuttle.ID)

	s.want(s.get("/dbox"), 200, "Football", "DBox Badminton", "Badminton court", "/dbox-badminton/services/")
	s.want(s.get("/dbox-badminton"), 200, "Badminton court", "/dbox/services/")

	// The other owner: a different link, and nothing of the first one's.
	play, station := s.owner("play@example.com", "Play Station")
	play.newService(service("one", "Football"))
	s.wantNot(s.want(s.get("/"+station.Slug), 200, "/play-station/services/"), "/dbox")
	s.wantNot(s.get("/dbox").Body.String(), "/play-station")

	// Keeping one apart works from either side.
	v.goesTo(v.do("POST", "/share/together", url.Values{}), "/share?saved")
	s.wantNot(s.want(s.get("/dbox"), 200, "Football"), "Badminton")
	s.wantNot(s.want(s.get("/dbox-badminton"), 200, "Badminton court"), "/dbox/")
	v.goesTo(v.do("POST", "/share/together", url.Values{"together": {"1"}}), "/share?saved")
	s.want(s.get("/dbox"), 200, "Badminton court")

	s.want(v.do("GET", "/share/poster", nil), 200, "Badminton court · Football", "book.example/dbox-badminton")
	w := v.do("GET", "/share/qr.png", nil)
	if w.Header().Get("Content-Type") != "image/png" || !strings.Contains(w.Header().Get("Content-Disposition"), "dbox-badminton-qr.png") {
		t.Errorf("headers %v", w.Header())
	}
	img, err := png.Decode(bytes.NewReader(w.Body.Bytes()))
	if err != nil || img.Bounds().Dx() < 1000 {
		t.Fatalf("picture %v, %v", img, err)
	}
	if err := s.auth.SetDisabled(t.Context(), "dbox@example.com", true); err != nil {
		t.Fatal(err)
	}
	s.want(s.get("/"+dbox.Slug), 404)
}

func TestLinkIsUnique(t *testing.T) {
	s := newPaidSite(t)
	s.owner("dbox@example.com", "DBox")
	v := &visitor{site: s}
	v.goesTo(v.do("GET", "/setup/link?link=x", nil), "/login?next=%2Fsetup%2Flink%3Flink%3Dx")
	v.do("POST", "/signup", creds("two@example.com", "long enough"))
	ask := func(link string) string {
		return s.want(v.do("GET", "/setup/link?type=turf&zone=Asia/Dhaka&link="+url.QueryEscape(link), nil), 200)
	}
	if body := ask("box-d"); !strings.Contains(body, "book.example/box-d is available") {
		t.Error(body)
	}
	for _, link := range []string{"dbox", " DBox "} {
		if body := ask(link); !strings.Contains(body, "already uses that link") || !strings.Contains(body, `data-use-link="dbox-turf"`) || !strings.Contains(body, "dbox-dhaka") || !strings.Contains(body, "dbox-bd") {
			t.Errorf("%q: %s", link, body)
		}
	}
	s.wantNot(ask("no spaces"), "data-use-link")
	s.wantNot(ask(""), "field-error")
	if body := ask("login"); !strings.Contains(body, "used by this site") || !strings.Contains(body, "login-turf") {
		t.Error(body)
	}
	form := about("DBox", "")
	form.Set("type", "turf")
	s.want(v.do("POST", "/setup", form), 422, "already uses that link", `data-use-link="dbox-turf"`)
	form.Set("link", "dbox-turf")
	v.goesTo(v.do("POST", "/setup", form), "/services/new")
	s.wantNot(ask("dbox"), `data-use-link="dbox-turf"`)
}
