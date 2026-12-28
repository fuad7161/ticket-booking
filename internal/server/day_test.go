package server

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/notify"
	"bookingapp/internal/store"
)

// shop is an owner with a haircut service open on Wednesday 4 March 10-12,
// and one online booking at 10:00.
type shop struct {
	*visitor
	p       store.Provider
	svc     string // "/services/1"
	booking string // "/bookings/1"
	manage  string // "/b/..."
}

func (s *site) slotAt(svc string, at time.Time) string {
	s.t.Helper()
	var id int64
	if err := s.db.QueryRow(s.t.Context(), `SELECT id FROM slots WHERE service_id = $1 AND start_time = $2 ORDER BY id LIMIT 1`, strings.TrimPrefix(svc, "/services/"), at).Scan(&id); err != nil {
		s.t.Fatal(err)
	}
	return fmt.Sprint(id)
}

func (o *shop) bookOnline(at time.Time, name, tel string) (manage, own string) {
	o.t.Helper()
	form := url.Values{"time": {o.slotAt(o.svc, at)}, "key": {fmt.Sprintf("form-key-%012d", keys.Add(1))}, "name": {name}, "phone": {tel}}
	w := o.send("POST", "/"+o.p.Slug+o.svc+"/book", form, false)
	o.want(w, 303)
	var id int64
	if err := o.db.QueryRow(o.t.Context(), `SELECT max(id) FROM bookings`).Scan(&id); err != nil {
		o.t.Fatal(err)
	}
	return strings.TrimSuffix(w.Header().Get("Location"), "?new=1"), fmt.Sprintf("/bookings/%d", id)
}

func newShop(s *site, email, name string, form url.Values, booked ...bool) *shop {
	s.t.Helper()
	v, p := s.owner(email, name)
	o := &shop{visitor: v, p: p, svc: v.newService(form)}
	v.want(v.do("POST", o.svc+"/hours", url.Values{"open-3": {"1"}, "from-3": {"10:00"}, "to-3": {"14:00"}, "day": {"3"}, "time": {"10:00"}}), 303)
	if len(booked) > 0 && !booked[0] {
		return o
	}
	o.manage, o.booking = o.bookOnline(s.at(0, 0), "Rahim Uddin", "01711-000001")
	return o
}

func TestRunningTheDay(t *testing.T) {
	s := newSite(t)
	o := newShop(s, "a@example.com", "Salon", service("one", "Haircut"))
	const wed = "/dashboard?date=2026-03-04"
	s.want(o.do("GET", "/dashboard", nil), 200, "Today", "No bookings yet.", "Check in with a booking code")
	body := s.want(o.do("GET", wed, nil), 200, "Wednesday", "Rahim Uddin", "1 booking", "wa.me/8801711000001", "Remind", "Cancel this day")
	s.wantNot(body, "Check in", "No-show") // too early
	s.want(o.do("GET", "/dashboard?date=junk", nil), 200, "Today")
	s.want(o.do("GET", "/bookings?date=2026-03-04", nil), 200, "Rahim Uddin", "Wednesday", "4 Mar", "Nothing booked")
	s.want(o.do("GET", "/bookings?q=rahim", nil), 200, "Rahim Uddin")
	for _, tel := range []string{"000001", "01711-000001", "008801711000001", "+880 1711"} {
		s.want(o.do("GET", "/bookings?q="+url.QueryEscape(tel), nil), 200, "Rahim Uddin")
	}
	s.want(o.do("GET", "/bookings?q=%25", nil), 200, "Nothing found")

	s.want(o.do("GET", o.booking, nil), 200, "Booking code", "BDT 500", "online", "Move to another time")
	s.want(o.do("POST", o.booking+"/message", url.Values{"message": {" "}}), 422, "Write a message first")
	o.goesTo(o.do("POST", o.booking+"/message", url.Values{"message": {"Please come 5 minutes early"}}), o.booking+"?done=message")
	s.want(s.get(o.manage), 200, "Please come 5 minutes early")
	s.want(o.do("POST", o.booking+"/attended", nil), 422, "opens 1 hour before")
	s.want(o.do("POST", o.booking+"/junk", nil), 404)

	// Reminders: one tap each, ticked once done.
	s.want(o.do("GET", "/bookings/reminders", nil), 200, "Nobody is booked")
	s.want(o.do("GET", "/bookings/reminders?date=2026-03-04", nil), 200, "Rahim Uddin", "sms:+8801711000001", "SMS")
	o.do("POST", o.booking+"/remind", nil)
	s.want(o.do("GET", wed, nil), 200, "Reminded")

	// The owner adds a phone booking.
	s.want(o.do("GET", "/bookings/new?date=2026-03-04", nil), 200, "Wednesday, 4 March 2026", "11:00 AM")
	s.wantNot(o.do("GET", "/bookings/new?date=2026-03-04", nil).Body.String(), "10:00 AM")
	add := url.Values{"service": {strings.TrimPrefix(o.svc, "/services/")}, "date": {"2026-03-04"}, "key": {"a-key-that-is-long-enough"}, "name": {"Karim"}, "phone": {"01711-000002"}}
	s.want(o.do("POST", "/bookings/new", add), 422, "Pick a time.", `value="Karim"`)
	add.Set("time", o.slotAt(o.svc, s.at(1, 0)))
	add.Set("phone", "12")
	s.want(o.do("POST", "/bookings/new", add), 422, "valid phone number")
	add.Set("phone", "01711-000002")
	w := o.do("POST", "/bookings/new", add)
	s.want(w, 303)
	karim := strings.TrimSuffix(w.Header().Get("Location"), "?done=added")
	if again := o.do("POST", "/bookings/new", add); again.Header().Get("Location") != w.Header().Get("Location") {
		t.Error("a double tap made a second booking")
	}
	add.Set("key", "another-key-long-enough")
	s.want(o.do("POST", "/bookings/new", add), 422, "just taken")
	s.want(o.do("GET", karim+"?done=added", nil), 200, "Booking added.", "by you")

	// Move it; the page offers its free times only.
	s.want(o.do("GET", karim+"/move", nil), 200, "Move booking", "12:00 PM")
	s.want(o.do("POST", karim+"/move", nil), 422, "Pick a time first")
	s.want(o.do("POST", karim+"/move", url.Values{"time": {o.slotAt(o.svc, s.at(0, 0))}}), 422, "just taken")
	o.goesTo(o.do("POST", karim+"/move", url.Values{"time": {o.slotAt(o.svc, s.at(2, 0))}}), karim+"?done=moved")

	o.do("POST", karim+"/remind", nil)
	s.want(o.do("GET", karim, nil), 200, "Reminded")
	o.goesTo(o.do("POST", karim+"/move", url.Values{"time": {o.slotAt(o.svc, s.at(3, 0))}}), karim+"?done=moved")
	s.wantNot(s.want(o.do("GET", karim, nil), 200), "Reminded") // that was about the old time

	// On the day: check in by code, no-show, correction.
	s.clk.Set(s.at(0, 5))
	s.want(o.do("POST", "/bookings/check-in", url.Values{"code": {"XXXX XXXX"}}), 422, "find a booking with that code", `value="XXXX XXXX"`)
	var code string
	if err := s.db.QueryRow(t.Context(), `SELECT code FROM bookings WHERE id = $1`, strings.TrimPrefix(o.booking, "/bookings/")).Scan(&code); err != nil {
		t.Fatal(err)
	}
	o.goesTo(o.do("POST", "/bookings/check-in", url.Values{"code": {strings.ToLower(code[:4] + " " + code[4:])}}), o.booking)
	s.want(o.do("GET", "/dashboard", nil), 200, "Attended", "No-show")
	id := strings.TrimPrefix(o.booking, "/bookings/")
	o.goesTo(o.do("POST", o.booking+"/no-show", url.Values{"day": {"2026-03-04"}}), wed+"#b-"+id)
	s.want(o.do("POST", o.booking+"/cancel", nil), 422, "already marked as no-show")

	// Cancel with a reason, and tell the customer.
	o.goesTo(o.do("POST", karim+"/cancel", url.Values{"reason": {"Power cut"}}), karim+"?done=cancelled")
	s.want(o.do("GET", karim, nil), 200, "Power cut", "Let Karim know", "book.example%2F"+o.p.Slug)
	s.want(o.do("GET", "/bookings/calls?date=2026-03-04", nil), 200, "Karim", "wa.me")

	// Export: safe for Excel.
	csv := o.do("GET", "/bookings/export.csv", nil)
	s.want(csv, 200, "Rahim Uddin", "No-show", "2026-03-04,10:00,Haircut")
	if !strings.Contains(csv.Header().Get("Content-Disposition"), "attachment") {
		t.Error("the export opens instead of downloading")
	}
}

func TestCSVText(t *testing.T) {
	for in, want := range map[string]string{"=1+1": "'=1+1", "@x": "'@x", "-5": "'-5", "+880": "'+880", "Rahim": "Rahim", "": ""} {
		if got := csvText(in); got != want {
			t.Errorf("%q became %q", in, got)
		}
	}
}

func TestCancelDayAndSession(t *testing.T) {
	s := newSite(t)
	o := newShop(s, "a@example.com", "Salon", service("one", "Haircut"))
	_, second := o.bookOnline(s.at(2, 0), "Mina", "01711-000002")
	s.want(o.do("GET", "/bookings/cancel-day?date=2026-03-04", nil), 200, "Booked now (2)", "Rahim Uddin", "Mina")
	s.want(o.do("POST", "/bookings/cancel-day", url.Values{"date": {"junk"}}), 404)
	o.goesTo(o.do("POST", "/bookings/cancel-day", url.Values{"date": {"2026-03-04"}, "reason": {"Sick"}}), "/bookings/calls?date=2026-03-04")
	s.want(o.do("GET", "/bookings/calls?date=2026-03-04", nil), 200, "Tell your customers", "Rahim Uddin", "Mina", "Sick")
	s.want(s.get(o.manage), 200, "Sick")
	s.want(o.do("GET", second, nil), 200, "Cancelled")
	s.wantNot(s.want(s.get("/"+o.p.Slug+o.svc), 200), "Wednesday, 4 March")

	y := newShop(s, "b@example.com", "Studio", service("group", "Yoga"))
	body := s.want(y.do("GET", "/dashboard?date=2026-03-04", nil), 200, "1 person", "Cancel all")
	session := regexp.MustCompile(`/bookings/session/\d+/cancel`).FindString(body)
	s.want(y.do("GET", session, nil), 200, "Cancel Yoga?", "Rahim Uddin")
	y.goesTo(y.do("POST", session, url.Values{"reason": {"Teacher away"}}), "/bookings/calls?date=2026-03-04")
	s.want(s.get(y.manage), 200, "Teacher away")
	y.goesTo(y.do("POST", session, nil), "/bookings/calls?date=2026-03-04") // twice is fine
	s.want(o.do("GET", session, nil), 404)
	s.want(o.do("POST", session, nil), 404)
}

func TestNews(t *testing.T) {
	s := newSite(t)
	o := newShop(s, "a@example.com", "Salon", service("one", "Haircut"))
	s.want(o.do("GET", "/dashboard/bell", nil), 200, "1 new")
	_, second := o.bookOnline(s.at(2, 0), "Mina", "01711-000002")
	s.want(o.do("GET", "/dashboard/bell", nil), 200, "2 new")
	s.want(o.do("GET", "/dashboard/news", nil), 200, "New booking from Mina", "Mark all as read", second)
	o.do("GET", second, nil) // opening it reads it
	s.want(o.do("GET", "/dashboard/bell", nil), 200, "1 new")
	s.want(s.send("POST", o.manage+"/cancel", nil, false), 303)
	page := s.want(o.do("GET", "/dashboard/news", nil), 200, "Cancelled by Rahim Uddin")
	newest := regexp.MustCompile(`name="newest" value="(\d+)"`).FindStringSubmatch(page)[1]
	o.goesTo(o.do("POST", "/dashboard/news", url.Values{"newest": {newest}}), "/dashboard/news")
	s.wantNot(s.want(o.do("GET", "/dashboard/bell", nil), 200), " new")
}

func TestCustomerRights(t *testing.T) {
	s := newSite(t)
	o := newShop(s, "a@example.com", "Salon", service("one", "Haircut"))
	s.want(o.do("POST", o.booking+"/forget", nil), 422, "still has an upcoming booking")
	o.goesTo(o.do("POST", o.booking+"/block", nil), o.booking+"?done=block")
	form := url.Values{"time": {o.slotAt(o.svc, s.at(1, 0))}, "key": {"some-key-long-enough"}, "name": {"Rahim"}, "phone": {"01711-000001"}}
	page := "/" + o.p.Slug + o.svc + "/book"
	s.want(s.send("POST", page, form, false), 422, "can&#39;t book online")
	o.goesTo(o.do("POST", o.booking+"/unblock", nil), o.booking+"?done=unblock")
	s.want(o.do("GET", "/business", nil), 200, `name="upcoming"`, `value="3"`)
	settings := url.Values{"name": {"Salon"}, "phone": {"01711-000009"}, "upcoming": {"0"}}
	s.want(o.do("POST", "/business", settings), 422)
	settings.Set("upcoming", "1")
	o.goesTo(o.do("POST", "/business", settings), "/business?saved")
	s.want(s.send("POST", page, form, false), 422, "already has the most upcoming bookings")
	form.Set("website", "x")
	s.want(s.send("POST", page, form, false), 422, "wait")

	o.goesTo(o.do("POST", o.booking+"/block", nil), o.booking+"?done=block")
	o.goesTo(o.do("POST", o.booking+"/cancel", url.Values{"reason": {"Sorry Rahim"}}), o.booking+"?done=cancelled")
	o.goesTo(o.do("POST", o.booking+"/forget", nil), o.booking+"?done=forget")
	for _, path := range []string{o.booking, "/dashboard?date=2026-03-04", "/bookings/calls?date=2026-03-04", "/bookings/export.csv", "/dashboard/news"} {
		s.wantNot(s.want(o.do("GET", path, nil), 200), "Rahim", "1711", "tel:", "wa.me")
	}
	if n := bookingtest.Count(t, s.db, `SELECT (SELECT count(*) FROM blocked_phones) + (SELECT count(*) FROM audit_log a WHERE a::text LIKE '%Rahim%')`); n != 0 {
		t.Errorf("%d traces of the customer are left", n)
	}
}

func TestBookingLimits(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	slot := s.p.Slot(t, svc, s.at(0, 0))
	form := details(slot)
	form.Set("time", "999999") // nobody's time: counts as a try, books nothing
	for range 10 {
		s.send("POST", s.serviceURL(svc)+"/book", form, false)
	}
	s.want(s.send("POST", s.serviceURL(svc)+"/book", details(slot), false), 422, "wait")
	other := details(slot)
	other.Set("phone", "01711-000777")
	s.want(s.send("POST", s.serviceURL(svc)+"/book", other, false), 303)
	for range 30 {
		s.get("/b/nonsense")
	}
	s.want(s.get("/b/nonsense"), 429)
}

// Nobody can see or change another business's bookings.
func TestDayIsSeparate(t *testing.T) {
	s := newSite(t)
	a := newShop(s, "a@example.com", "First", service("one", "Haircut"))
	b := newShop(s, "b@example.com", "Second", service("one", "Haircut"))
	before := bookingtest.Count(t, s.db, `SELECT count(*) FROM audit_log`)
	for _, path := range []string{a.booking, a.booking + "/move"} {
		s.want(b.do("GET", path, nil), 404)
	}
	for _, action := range []string{"attended", "no-show", "cancel", "message", "block", "unblock", "forget", "remind", "move"} {
		form := url.Values{"message": {"x"}, "time": {b.slotAt(b.svc, s.at(1, 0))}}
		s.want(b.do("POST", a.booking+"/"+action, form), 404)
		(&visitor{site: s}).goesTo((&visitor{site: s}).do("POST", a.booking+"/"+action, form), "/login")
	}
	var code string
	if err := s.db.QueryRow(t.Context(), `SELECT code FROM bookings WHERE id = $1`, strings.TrimPrefix(a.booking, "/bookings/")).Scan(&code); err != nil {
		t.Fatal(err)
	}
	s.want(b.do("POST", "/bookings/check-in", url.Values{"code": {code}}), 422, "find a booking with that code")
	// A's time can't be used by B, nor B's booking be moved there.
	add := url.Values{"service": {strings.TrimPrefix(b.svc, "/services/")}, "date": {"2026-03-04"}, "key": {"a-key-that-is-long-enough"}, "name": {"X"}, "phone": {"01711-000002"}, "time": {a.slotAt(a.svc, s.at(1, 0))}}
	s.want(b.do("POST", "/bookings/new", add), 422, "no longer free")
	s.want(b.do("POST", b.booking+"/move", url.Values{"time": {add.Get("time")}}), 404)
	if n := bookingtest.Count(t, s.db, `SELECT count(*) FROM audit_log`); n != before {
		t.Errorf("%d changes were made", n-before)
	}
	csv := s.want(b.do("GET", "/bookings/export.csv", nil), 200)
	if strings.Count(csv, "Rahim") != 1 {
		t.Error("the export has another business's bookings")
	}
}

func (s *site) mailOn() {
	jobs, err := river.NewClient(riverpgxv5.New(s.db), &river.Config{})
	if err != nil {
		s.t.Fatal(err)
	}
	s.auth.UseMail(&notify.Outbox{Jobs: jobs, Key: []byte("key"), Queue: "notify_test"})
}

// mailedLink is the newest link of a kind: what the email would hold.
func (s *site) mailedLink(kind string) string {
	s.t.Helper()
	var nonce string
	if err := s.db.QueryRow(s.t.Context(), `SELECT args->>'nonce' FROM river_job WHERE kind = 'notify.email' AND args->>'mail' = $1 ORDER BY id DESC LIMIT 1`, kind).Scan(&nonce); err != nil {
		s.t.Fatal(err)
	}
	mac := hmac.New(sha256.New, []byte("key"))
	mac.Write([]byte("account-link\x00" + nonce))
	return base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}

func TestPageOpensOnceConfirmed(t *testing.T) {
	s := newSite(t)
	s.mailOn()
	o := newShop(s, "a@example.com", "Salon", service("one", "Haircut"), false)
	v, p := o.visitor, o.p
	s.want(v.do("GET", "/dashboard", nil), 200, "Confirm your email", `href="/share?new"`)
	// The end of the setup must not say the page is open while it is not.
	s.wantNot(s.want(v.do("GET", "/share?new", nil), 200, "Step 5 of 5", "Confirm your email", "a@example.com", "/setup/waiting"), "live!", "wa.me")
	s.wantNot(s.want(v.do("GET", "/share", nil), 200, "Confirm your email"), "Step 5", "wa.me")
	s.want(v.do("GET", "/setup/waiting", nil), 204)
	s.want(s.get("/"+p.Slug), 404, "open yet")
	s.want(s.get("/"+s.p.Provider.Slug), 200) // demo business without an account
	v.goesTo(v.do("POST", "/account/confirm", nil), "/share?new&mail=soon")
	s.want(v.do("GET", "/share?new&mail=soon", nil), 200, "few minutes ago")
	s.clk.Advance(11 * time.Minute)
	v.goesTo(v.do("POST", "/account/confirm", nil), "/share?new&mail=sent")
	s.want(v.do("GET", "/share?new&mail=sent", nil), 200, "new link")

	w := s.get("/verify/some-secret")
	s.want(w, 200, "Confirm my email")
	if w.Header().Get("Cache-Control") != "no-store" || !strings.Contains(w.Header().Get("X-Robots-Tag"), "noindex") {
		t.Error("a secret page may be cached or indexed")
	}
	s.want(s.send("POST", "/verify/some-secret", nil, false), 422, "work any more")
	if strings.Contains(s.logs.String(), "some-secret") {
		t.Error("a secret link is in the logs")
	}

	// Tapped in the same browser: straight on to sharing.
	link := "/verify/" + s.mailedLink(notify.MailVerify)
	v.goesTo(v.do("POST", link, nil), "/share?new")
	s.want(v.do("GET", "/share?new", nil), 200, "live!", "wa.me")
	v.goesTo(v.do("GET", "/setup/waiting", nil), "/share?new")
	s.want(s.get("/"+p.Slug), 200, "Salon")
	s.wantNot(s.want(v.do("GET", "/dashboard", nil), 200, "Share your page"), "Confirm your email")
	s.want(v.do("POST", link, nil), 422, "work any more", `href="/dashboard"`)
}

func TestConfirmElsewhere(t *testing.T) {
	s := newSite(t)
	s.mailOn()
	v := &visitor{site: s}
	v.do("POST", "/signup", creds("a@example.com", "long enough"))
	phone := &visitor{site: s} // the email is read on another device
	phone.goesTo(phone.do("POST", "/verify/"+s.mailedLink(notify.MailVerify), nil), "/login?confirmed")
	s.want(phone.do("GET", "/login?confirmed", nil), 200, "Email confirmed")

	// A new address, once confirmed, is not a step of the setup.
	s.clk.Advance(11 * time.Minute)
	v.goesTo(v.do("POST", "/account/email", url.Values{"email": {"b@example.com"}, "email_password": {"long enough"}}), "/account?sent")
	v.goesTo(v.do("POST", "/verify/"+s.mailedLink(notify.MailChangeEmail), nil), "/account?confirmed")
	s.want(v.do("GET", "/account?confirmed", nil), 200, "b@example.com", "new email address is saved")

	// Before the business exists it leads to the setup.
	w := &visitor{site: s}
	w.do("POST", "/signup", creds("c@example.com", "long enough"))
	w.goesTo(w.do("POST", "/verify/"+s.mailedLink(notify.MailVerify), nil), "/setup")

	s.want(s.send("POST", "/reset", url.Values{"email": {"b@example.com"}}, false), 200, "Back to log in")
	w = &visitor{site: s}
	w.goesTo(w.do("POST", "/reset/"+s.mailedLink(notify.MailReset), url.Values{"password": {"a new password"}}), "/login?reset")
	s.want(w.do("GET", "/login?reset", nil), 200, "Password saved")
}

func TestResetPages(t *testing.T) {
	s := newSite(t)
	s.want(s.get("/login"), 200, "Forgot your password?")
	s.wantNot(s.want(s.get("/reset"), 200, "new password"), `action="/reset"`) // no email: a person helps
	s.mailOn()
	s.owner("a@example.com", "Salon")
	s.want(s.get("/reset"), 200, "Email me a link")
	s.want(s.send("POST", "/reset", url.Values{"email": {"junk"}}, false), 422, "name@example.com")
	known := s.want(s.send("POST", "/reset", url.Values{"email": {"a@example.com"}}, false), 200)
	unknown := s.want(s.send("POST", "/reset", url.Values{"email": {"b@example.com"}}, false), 200)
	if strings.ReplaceAll(known, "a@example.com", "") != strings.ReplaceAll(unknown, "b@example.com", "") {
		t.Error("the answer shows who has an account")
	}
	s.want(s.get("/reset/nonsense"), 422, "work any more", `href="/reset"`)
	s.want(s.send("POST", "/reset", url.Values{"email": {"a@example.com"}, "website": {"x"}}, false), 429)
	for range 10 {
		s.send("POST", "/reset", url.Values{"email": {"c@example.com"}}, false)
	}
	s.want(s.send("POST", "/reset", url.Values{"email": {"c@example.com"}}, false), 429)
}

func TestPushRoutes(t *testing.T) {
	s := newSite(t)
	o := newShop(s, "a@example.com", "Salon", service("one", "Haircut"))
	sub := url.Values{"endpoint": {"https://fcm.googleapis.com/fcm/send/x"}, "p256dh": {strings.Repeat("k", 87)}, "auth": {strings.Repeat("a", 22)}}
	s.want(o.do("POST", "/account/push", sub), 404) // off for the whole site
	s.wantNot(s.want(s.get(o.manage), 200), "data-push")

	jobs, err := river.NewClient(riverpgxv5.New(s.db), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s.deps.Config.VAPIDPublicKey = "public-key"
	s.deps.Push = &notify.Subscriptions{DB: s.db, Hooks: &notify.Hooks{Jobs: jobs, Clock: s.clk, Queue: "notify_test"}}
	s.h = New(s.deps)
	s.want(s.get(o.manage), 200, `data-key="public-key"`, `data-url="`+o.manage+`/push"`)
	s.want(o.do("GET", "/dashboard/news", nil), 200, `data-url="/account/push"`)
	s.want(o.do("POST", "/account/push", sub), 204)
	s.want(s.send("POST", o.manage+"/push", sub, false), 204)
	s.want(s.send("POST", "/b/nonsense/push", sub, false), 404)
	count := func() int { return bookingtest.Count(t, s.db, `SELECT count(*) FROM push_subscriptions`) }
	if n := count(); n != 2 {
		t.Errorf("%d subscriptions, want 2", n)
	}
	sub.Set("stop", "1")
	s.want(s.send("POST", o.manage+"/push", sub, false), 204)
	if n := count(); n != 1 {
		t.Errorf("%d subscriptions, want the owner's", n)
	}
	sub.Del("stop")
	sub.Set("endpoint", "https://localhost/x")
	s.want(o.do("POST", "/account/push", sub), 422)
}

func TestPlainPages(t *testing.T) {
	s := newSite(t)
	s.want(s.get("/privacy"), 200, "Privacy policy")
	s.want(s.get("/terms"), 200, "Terms")
	w := s.get("/sw.js")
	s.want(w, 200, "showNotification")
	if !strings.Contains(w.Header().Get("Content-Type"), "javascript") || w.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("service worker headers %v", w.Header())
	}
	if w := s.get("/static/app.webmanifest"); w.Code != 200 || w.Header().Get("Content-Type") != "application/manifest+json" {
		t.Errorf("manifest %d %v", w.Code, w.Header())
	}
}
