package server

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"golang.org/x/crypto/bcrypt"

	"bookingapp/internal/auth"
	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	businesses "bookingapp/internal/business"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/config"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

var now0 = time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC) // Mon 10:00 in Dhaka

// site is the whole app on a real database, with one business.
type site struct {
	t    *testing.T
	h    http.Handler
	db   *pgxpool.Pool
	clk  *clock.Fake
	eng  *booking.Engine
	p    bookingtest.Provider
	logs *bytes.Buffer
	auth *auth.Service
	deps Deps
}

func newSite(t *testing.T) *site {
	t.Helper()
	t.Parallel()
	db := dbtest.New(t)
	clk := clock.NewFake(now0)
	eng, err := booking.New(booking.Config{DB: db, Clock: clk, TokenKey: bookingtest.TokenKey})
	if err != nil {
		t.Fatal(err)
	}
	base, _ := url.Parse("https://book.example")
	accounts, err := auth.New(db, clk, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	s := &site{t: t, db: db, clk: clk, eng: eng, p: bookingtest.NewProvider(t, db), logs: logs, auth: accounts}
	s.deps = Deps{
		Config: config.Config{Env: config.EnvDev, BaseURL: base, RequestTimeout: 10 * time.Second},
		Logger: slog.New(slog.NewTextHandler(logs, nil)), Clock: clk, DB: db, Queries: store.New(db), Bookings: eng,
		Auth: accounts, Business: businesses.New(db, clk, schedule.NewGenerator(db, clk)),
	}
	s.h = New(s.deps)
	t.Cleanup(func() { bookingtest.AssertInvariants(t, db) })
	return s
}

func (s *site) at(h, m int) time.Time { // two days ahead, 10:00 in Dhaka + h:m
	return now0.Add(48*time.Hour + time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

func (s *site) send(method, path string, form url.Values, htmx bool) *httptest.ResponseRecorder {
	s.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	r := httptest.NewRequest(method, path, body)
	if form != nil {
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if htmx {
		r.Header.Set("HX-Request", "true")
	}
	w := httptest.NewRecorder()
	s.h.ServeHTTP(w, r)
	return w
}

func (s *site) get(path string) *httptest.ResponseRecorder { return s.send("GET", path, nil, false) }

func (s *site) want(w *httptest.ResponseRecorder, status int, texts ...string) string {
	s.t.Helper()
	body := w.Body.String()
	if w.Code != status {
		s.t.Fatalf("status %d, want %d\n%s", w.Code, status, body)
	}
	for _, text := range texts {
		if !strings.Contains(body, text) {
			s.t.Errorf("page should contain %q\n%s", text, body)
		}
	}
	return body
}

func (s *site) wantNot(body string, texts ...string) {
	s.t.Helper()
	for _, text := range texts {
		if strings.Contains(body, text) {
			s.t.Errorf("page should not contain %q", text)
		}
	}
}

func (s *site) serviceURL(svc store.Service) string {
	return fmt.Sprintf("/%s/services/%d", s.p.Provider.Slug, svc.ID)
}

var keys atomic.Int64

func details(slot store.Slot) url.Values {
	return url.Values{
		"time": {fmt.Sprint(slot.ID)}, "key": {fmt.Sprintf("form-key-%012d", keys.Add(1))},
		"name": {"Rahim Uddin"}, "phone": {"01711-000001"},
	}
}

// book makes a booking through the form and returns its manage path.
func (s *site) book(svc store.Service, form url.Values) string {
	s.t.Helper()
	w := s.send("POST", s.serviceURL(svc)+"/book", form, false)
	s.want(w, http.StatusSeeOther)
	path, found := strings.CutSuffix(w.Header().Get("Location"), "?new=1")
	if !found || !strings.HasPrefix(path, "/b/") {
		s.t.Fatalf("redirected to %q", w.Header().Get("Location"))
	}
	return path
}

func (s *site) bookings() int { return bookingtest.Count(s.t, s.db, `SELECT count(*) FROM bookings`) }

func haircut() store.CreateServiceParams { return bookingtest.Appointment("Haircut", 30*time.Minute) }

func yoga() store.CreateServiceParams {
	p := bookingtest.Ticket("Yoga", time.Hour)
	price := int64(50000)
	p.PriceMinor = &price
	return p
}

// The M3 exit check: book → find it again → move → cancel.
func TestCustomerJourney(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	ten, noon := s.p.Slot(t, svc, s.at(0, 0)), s.p.Slot(t, svc, s.at(2, 0))
	slug := "/" + s.p.Provider.Slug

	s.want(s.get(slug), 200, "Haircut", "30 min", "BDT 300", s.serviceURL(svc), "tel:+8801700000000", "https://wa.me/8801700000000")
	s.want(s.get(s.serviceURL(svc)), 200, "Wednesday, 4 March 2026", "10:00 AM", "12:00 PM", "Dhaka time")
	page := s.want(s.get(fmt.Sprintf("%s/book?time=%d", s.serviceURL(svc), ten.ID)), 200,
		"Wednesday, 4 March", ">10:00</span>", "Book this time", `name="key"`)
	s.wantNot(page, "How many people", "spots left")

	path := s.book(svc, details(ten))
	page = s.want(s.get(path+"?new=1"), 200, "You&#39;re booked!", "Rahim Uddin", "Confirmed",
		"calendar.ics", "calendar.google.com", "https://wa.me/?text=", "https://book.example"+path, "Move to another time", "Cancel booking")
	s.wantNot(page, "ticket-qr")

	code := regexp.MustCompile(`data-code="([2-9A-Z]{4} [2-9A-Z]{4})"`).FindStringSubmatch(page)
	if code == nil {
		t.Fatal("no booking code on the page")
	}
	w := s.send("POST", slug+"/find", url.Values{"phone": {"+880 1711 000001"}, "code": {strings.ToLower(code[1])}}, false)
	s.want(w, http.StatusSeeOther)
	if w.Header().Get("Location") != path {
		t.Errorf("find went to %q, want %q", w.Header().Get("Location"), path)
	}

	early := s.p.Slot(t, svc, s.at(-24, 0))
	s.want(s.get(path+"/move"), 200, "Wednesday, 4 March 2026")
	s.wantNot(s.get(path+"/move").Body.String(), fmt.Sprintf(`value="%d"`, early.ID))
	s.want(s.get(path+"/move"), 200, "Move your booking", "12:00 PM", fmt.Sprintf(`value="%d"`, noon.ID))
	w = s.send("POST", path+"/move", url.Values{"time": {fmt.Sprint(noon.ID)}}, true)
	if w.Header().Get("HX-Redirect") != path {
		t.Errorf("HX-Redirect = %q", w.Header().Get("HX-Redirect"))
	}
	s.want(s.get(path), 200, "Wed, 4 Mar 2026 at 12:00 PM")

	s.want(s.send("POST", path+"/cancel", url.Values{}, false), http.StatusSeeOther)
	page = s.want(s.get(path), 200, "Cancelled", "Book another time")
	s.wantNot(page, "Move to another time", "calendar.ics", "You can't undo")
	// Cancelling twice (double tap) is harmless.
	s.want(s.send("POST", path+"/cancel", url.Values{}, false), http.StatusSeeOther)
	s.want(s.get(path+"/calendar.ics"), 404)
	if got := s.p.GetSlot(t, noon.ID).BookedCount; got != 0 {
		t.Errorf("booked count %d after cancel", got)
	}
}

func TestTicketPages(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, yoga())
	slot := s.p.Slot(t, svc, s.at(0, 0))

	s.want(s.get("/"+s.p.Provider.Slug), 200, "Get tickets", "BDT 500 each")
	s.want(s.get(s.serviceURL(svc)), 200, "20 spots left")
	page := s.want(s.get(fmt.Sprintf("%s/book?time=%d", s.serviceURL(svc), slot.ID)), 200, "How many people?", "Get tickets", `value="5"`)
	s.wantNot(page, `value="6"`)

	form := details(slot)
	form.Set("quantity", "3")
	s.want(s.get(s.book(svc, form)), 200, "ticket-qr", "BDT 1,500")
	s.want(s.get(s.serviceURL(svc)), 200, "17 spots left")

	// Users never see internal words.
	for _, path := range []string{"/" + s.p.Provider.Slug, s.serviceURL(svc)} {
		text := strings.ToLower(regexp.MustCompile(`<[^>]*>`).ReplaceAllString(s.get(path).Body.String(), " "))
		s.wantNot(text, "slot", "capacity", "idempotency", "preset")
	}
}

func TestBookValidation(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	slot := s.p.Slot(t, svc, s.at(0, 0))
	post := s.serviceURL(svc) + "/book"

	tests := []struct {
		name, field, value string
		want               []string
	}{
		{"no name", "name", "  ", []string{"Enter your name.", "01711-000001"}},
		{"long name", "name", strings.Repeat("a", 101), []string{"shorter name"}},
		{"bad phone", "phone", "12", []string{"valid phone number", "Rahim Uddin", `value="12"`}},
		{"zero people", "quantity", "0", []string{"Choose how many"}},
		{"escaped", "name", `<script>alert(1)</script>` + strings.Repeat("x", 100), []string{"&lt;script&gt;"}},
	}
	for _, tt := range tests {
		form := details(slot)
		form.Set(tt.field, tt.value)
		body := s.want(s.send("POST", post, form, true), 422, append(tt.want, form.Get("key"))...)
		if strings.Contains(body, "<html") {
			t.Errorf("%s: HTMX should get only the form", tt.name)
		}
		s.want(s.send("POST", post, form, false), 422, "<html")
	}
	if n := s.bookings(); n != 0 {
		t.Errorf("%d bookings made", n)
	}
}

func TestDoubleSubmitMakesOneBooking(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	form := details(s.p.Slot(t, svc, s.at(0, 0)))
	if a, b := s.book(svc, form), s.book(svc, form); a != b {
		t.Errorf("two links: %s, %s", a, b)
	}
	if n := s.bookings(); n != 1 {
		t.Errorf("%d bookings", n)
	}
}

func TestJustTakenOffersNearestTimes(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	slot := s.p.Slot(t, svc, s.at(2, 0))
	near := s.p.Slot(t, svc, s.at(3, 0))
	s.book(svc, details(slot))

	form := details(slot)
	form.Set("name", "Karima")
	form.Set("phone", "01811000002")
	s.want(s.send("POST", s.serviceURL(svc)+"/book", form, true), 422,
		"that time was just taken", "Here are the nearest free times", "Wed, 4 Mar 2026 at 1:00 PM",
		fmt.Sprintf(`value="%d"`, near.ID), `value="Karima"`, `value="01811000002"`, form.Get("key"))
	// Opening an old link to a taken time offers the same.
	s.want(s.get(fmt.Sprintf("%s/book?time=%d", s.serviceURL(svc), slot.ID)), 200, "isn&#39;t available any more", "1:00 PM")

	// Picking an alternative works with the same form.
	form.Set("time", fmt.Sprint(near.ID))
	s.book(svc, form)
	// Nothing left at all.
	s.want(s.send("POST", s.serviceURL(svc)+"/book", details(slot), true), 422, "no other free times", "See all times")
	s.want(s.get(s.serviceURL(svc)), 200, "No free times right now")
}

func TestBookProblems(t *testing.T) {
	s := newSite(t)
	p := yoga()
	p.Capacity = 6
	svc := s.p.Service(t, p)
	slot := s.p.Slot(t, svc, s.at(0, 0))
	other := s.p.Slot(t, s.p.Service(t, haircut()), s.at(3, 0))
	soon := s.p.Slot(t, svc, now0.Add(time.Hour+30*time.Minute))
	post := s.serviceURL(svc) + "/book"
	try := func(slot store.Slot, qty string) *httptest.ResponseRecorder {
		form := details(slot)
		form.Set("quantity", qty)
		return s.send("POST", post, form, true)
	}

	s.want(try(slot, "6"), 422, "You can book up to 5 at a time.")
	s.want(try(soon, "1"), 422, "closed 2 hours before the start", "nearest free times")
	s.want(try(other, "1"), 422, "available any more") // a time of another service

	form := details(slot)
	form.Set("quantity", "3")
	s.book(svc, form)
	s.want(try(slot, "4"), 422, "Only 3 spots left. Want to book 3?", `value="3" selected`)
	form = details(slot)
	form.Set("quantity", "3")
	s.book(svc, form)
	s.want(try(slot, "1"), 422, "just taken")
	s.want(s.get(s.serviceURL(svc)+"?date=2026-03-04"), 200)
	if n := s.bookings(); n != 2 {
		t.Errorf("%d bookings", n)
	}
}

func TestPickerDays(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	s.p.Slot(t, svc, s.at(0, 0))
	// 23:30 UTC on the 5th is 5:30 AM on the 6th in Dhaka.
	s.p.Slot(t, svc, time.Date(2026, 3, 5, 23, 30, 0, 0, time.UTC))

	body := s.want(s.send("GET", s.serviceURL(svc)+"?date=2026-03-06", nil, true), 200, "Friday, 6 March 2026", "5:30 AM")
	s.wantNot(body, "<html", "10:00 AM")
	s.want(s.get(s.serviceURL(svc)+"?date=2026-03-05"), 200, "No free times on this day", "Friday, 6 March 2026")
	s.want(s.get(s.serviceURL(svc)+"?date=junk"), 200, "Wednesday, 4 March 2026")
	if cc := s.get(s.serviceURL(svc)).Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control %q", cc)
	}
}

func TestMoveProblems(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	ten, noon, two := s.p.Slot(t, svc, s.at(0, 0)), s.p.Slot(t, svc, s.at(2, 0)), s.p.Slot(t, svc, s.at(4, 0))
	path := s.book(svc, details(ten))
	s.book(svc, details(noon))

	s.want(s.send("POST", path+"/move", url.Values{"time": {fmt.Sprint(noon.ID)}}, true), 422,
		"just taken", "Your booking hasn&#39;t changed", fmt.Sprintf(`value="%d"`, two.ID))
	s.want(s.send("POST", path+"/move", url.Values{}, true), 422, "Pick a new time first.")
	s.want(s.send("POST", path+"/move", url.Values{"time": {"999999"}}, false), 422, "no longer offered")

	// After the cut-off (24h) nothing can be changed online.
	s.clk.Set(s.at(0, 0).Add(-23 * time.Hour))
	page := s.want(s.get(path), 200, "Online changes closed 24 hours before the start", "+880 1700-000000", "Confirmed")
	s.wantNot(page, "Move to another time", "Yes, cancel it")
	s.want(s.get(path+"/move"), http.StatusSeeOther)
	s.want(s.send("POST", path+"/cancel", url.Values{}, false), http.StatusSeeOther)
	s.want(s.send("POST", path+"/move", url.Values{"time": {fmt.Sprint(two.ID)}}, false), http.StatusSeeOther)
	s.want(s.get(path), 200, "Confirmed", "10:00 AM")

	s.clk.Set(s.at(0, 10))
	s.want(s.get(path), 200, "already started")
}

func TestProviderCancelShowsReason(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	slot := s.p.Slot(t, svc, s.at(0, 0))
	path := s.book(svc, details(slot))
	if _, err := s.eng.CancelSlot(context.Background(), booking.CancelSlotInput{
		ProviderID: s.p.Provider.ID, SlotID: slot.ID, Actor: booking.Provider, Reason: "Sorry, I'm sick today",
	}); err != nil {
		t.Fatal(err)
	}
	s.want(s.get(path), 200, s.p.Provider.Name+" cancelled this booking", "Sorry, I&#39;m sick today", "Cancelled")
}

func TestFindIsLimited(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	path := s.book(svc, details(s.p.Slot(t, svc, s.at(0, 0))))
	b, err := s.eng.FindByManageToken(context.Background(), strings.TrimPrefix(path, "/b/"))
	if err != nil {
		t.Fatal(err)
	}
	find := func(phone, code string) *httptest.ResponseRecorder {
		return s.send("POST", "/"+s.p.Provider.Slug+"/find", url.Values{"phone": {phone}, "code": {code}}, false)
	}

	s.want(find("", ""), 422, "Enter the phone number")
	for range 15 { // success never uses up tries
		s.want(find("01711000001", b.Code), http.StatusSeeOther)
	}
	s.want(find("01811000002", b.Code), 422, "couldn&#39;t find a booking") // right code, wrong phone
	for range 10 {
		s.want(find("01711000001", "AAAAAAAA"), 422, "couldn&#39;t find a booking")
	}
	s.want(find("01711000001", b.Code), http.StatusTooManyRequests, "Too many tries")
	s.want(find("01811000002", "AAAAAAAA"), 422) // other numbers still work
	s.clk.Advance(16 * time.Minute)
	s.want(find("01711000001", b.Code), http.StatusSeeOther)
}

func TestMyBookings(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	path := s.book(svc, details(s.p.Slot(t, svc, s.at(0, 0))))
	form := url.Values{"token": {strings.TrimPrefix(path, "/b/"), "unknown"}}
	s.want(s.send("POST", "/"+s.p.Provider.Slug+"/my-bookings", form, true), 200, path, "Haircut", "Confirmed")

	other := bookingtest.NewProvider(t, s.db)
	s.wantNot(s.want(s.send("POST", "/"+other.Provider.Slug+"/my-bookings", form, true), 200), path)
	// Another business can't reach this one's service either.
	s.want(s.get(fmt.Sprintf("/%s/services/%d", other.Provider.Slug, svc.ID)), 404)
}

func TestManageLinkStaysPrivate(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	path := s.book(svc, details(s.p.Slot(t, svc, s.at(0, 0))))
	w := s.get(path)
	for k, v := range map[string]string{"Cache-Control": "no-store", "Referrer-Policy": "same-origin", "X-Robots-Tag": "noindex, nofollow"} {
		if got := w.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
	s.get(path + "/calendar.ics")
	if strings.Contains(s.logs.String(), strings.TrimPrefix(path, "/b/")) {
		t.Error("the secret link is in the logs")
	}
	s.want(s.get("/b/wrong"), 404)
}

func TestCalendarFile(t *testing.T) {
	s := newSite(t)
	p := haircut()
	p.Name = "চুল কাটা; wash, style and a really long service name to fold"
	svc := s.p.Service(t, p)
	path := s.book(svc, details(s.p.Slot(t, svc, s.at(0, 0))))
	w := s.get(path + "/calendar.ics")
	body := s.want(w, 200, "BEGIN:VCALENDAR\r\n", "DTSTART:20260304T040000Z\r\n", "DTEND:20260304T043000Z\r\n", "TRIGGER:-PT2H\r\n")
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/calendar") {
		t.Errorf("Content-Type %q", ct)
	}
	for _, line := range strings.Split(body, "\r\n") {
		if len(line) > 75 {
			t.Errorf("line of %d bytes: %q", len(line), line)
		}
	}
	if unfolded := strings.ReplaceAll(body, "\r\n ", ""); !strings.Contains(unfolded, `SUMMARY:চুল কাটা\; wash\, style`) {
		t.Errorf("summary missing:\n%s", unfolded)
	}
}

func TestArchivedBusinessAndService(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	slot := s.p.Slot(t, svc, s.at(0, 0))
	path := s.book(svc, details(slot))
	exec := func(sql string) {
		if _, err := s.db.Exec(context.Background(), sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE services SET archived_at = now()`)
	s.want(s.get(s.serviceURL(svc)), 404)
	s.want(s.get("/"+s.p.Provider.Slug), 200, "Nothing to book here yet")
	s.wantNot(s.want(s.get(path), 200, "Cancel booking"), "Move to another time")
	exec(`UPDATE providers SET archived_at = now()`)
	s.want(s.get("/"+s.p.Provider.Slug), 404)
	s.want(s.get(path), 200, "Confirmed")
}

func TestLimiter(t *testing.T) {
	clk := clock.NewFake(now0)
	l := newLimiter(clk, 2, time.Minute)
	want := func(key string, allowed bool) {
		t.Helper()
		if l.take(key) != allowed {
			t.Fatalf("take(%q): want %v", key, allowed)
		}
	}
	want("a", true)
	want("a", true)
	want("a", false)
	want("b", true) // the limit is per key
	l.refund("a")
	want("a", true)
	want("a", false)
	clk.Advance(time.Minute)
	want("a", true)
}

func TestChoosingWho(t *testing.T) {
	s := newSite(t)
	karim, rahim := s.p.Resource, s.p.Person(t, "Rahim")
	svc := s.p.Service(t, haircut())
	s.p.Link(t, svc, rahim)
	ten := []store.Slot{s.p.Slot(t, svc, s.at(0, 0)), s.p.SlotFor(t, svc, rahim, s.at(0, 0))}
	noon := s.p.Slot(t, svc, s.at(2, 0)) // only Karim
	who := func(r store.Resource) string { return fmt.Sprint(r.ID) }

	page := s.want(s.get(s.serviceURL(svc)), 200, "Any preference?", "Any available", "Rahim", "12:00 PM")
	if n := strings.Count(page, "10:00 AM"); n != 1 {
		t.Errorf("10:00 is shown %d times", n)
	}
	s.wantNot(s.want(s.get(s.serviceURL(svc)+"?with="+who(rahim)), 200, "10:00 AM", "&amp;with="+who(rahim)), "12:00 PM")

	// Rahim by name.
	form := details(ten[1])
	form.Set("with", who(rahim))
	first := s.book(svc, form)
	s.want(s.get(first), 200, "Rahim</dd>")
	// Rahim is taken now; his alternatives never include Karim's times.
	form = details(ten[1])
	form.Set("with", who(rahim))
	s.want(s.send("POST", s.serviceURL(svc)+"/book", form, true), 422, "just taken", "Rahim has no other free times right now")
	// Any available still works from an old link to Rahim's time.
	s.want(s.get(fmt.Sprintf("%s/book?time=%d", s.serviceURL(svc), ten[1].ID)), 200, "Wednesday, 4 March", ">10:00</span>")
	second := s.book(svc, details(ten[1]))
	s.want(s.get(second), 200, karim.Name+"</dd>")
	s.want(s.send("POST", s.serviceURL(svc)+"/book", details(ten[0]), true), 422, "just taken", "12:00 PM")

	// Moving starts with the booked person; "any" opens the others.
	s.want(s.get(first+"/move"), 200, "No free times right now", "Any available")
	s.want(s.get(first+"/move?with=any"), 200, "12:00 PM", fmt.Sprintf(`value="%d"`, noon.ID))
	w := s.send("POST", first+"/move", url.Values{"time": {fmt.Sprint(noon.ID)}, "with": {"any"}}, false)
	s.want(w, http.StatusSeeOther)
	s.want(s.get(first), 200, "12:00 PM", karim.Name+"</dd>")
}

// A business with one person never sees the choice.
func TestOnePersonHasNoChoice(t *testing.T) {
	s := newSite(t)
	svc := s.p.Service(t, haircut())
	slot := s.p.Slot(t, svc, s.at(0, 0))
	s.wantNot(s.get(s.serviceURL(svc)).Body.String(), "Any preference", "with=")
	s.wantNot(s.get(s.book(svc, details(slot))).Body.String(), s.p.Resource.Name+"</dd>")
}
