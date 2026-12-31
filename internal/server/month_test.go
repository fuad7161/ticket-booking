package server

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"bookingapp/internal/booking/bookingtest"
)

// The calendar of a turf: football and cricket set up with three grounds
// each, joined into the three real ones, then switched one by one on one day.
func TestCalendar(t *testing.T) {
	s := newSite(t) // Mon 2 March 2026
	v := &visitor{site: s}
	v.goesTo(v.do("POST", "/signup", creds("a@example.com", "a long password")), "/setup")
	form := about("Goal Box", "goal-box")
	form.Set("type", "turf")
	v.goesTo(v.do("POST", "/setup", form), "/services/new")
	open := url.Values{"open-3": {"1"}, "from-3": {"18:00"}, "to-3": {"21:00"}} // Wednesdays
	football := v.newService(service("one", "Football", "minutes", "60", "count", "3"))
	v.do("POST", football+"/hours", open)

	// A second game starts with the grounds that are there.
	page := s.want(v.do("GET", "/services/new?kind=one", nil), 200, "Grounds I already have", "Football 3")
	if !strings.Contains(page, `value="have" checked`) {
		t.Error("the second game doesn't start with the same grounds")
	}
	cricket := v.newService(service("one", "Cricket", "minutes", "60", "count", "3", "where", "new"))
	v.do("POST", cricket+"/hours", open)

	const day = "/calendar?date=2026-03-04"
	s.want(v.do("GET", day, nil), 200, "March 2026", "Wednesday, 4 March", "6 grounds in all", "Join them", "3 of 3 open", "Wednesday, 4 March 2026. Football: 3. Cricket: 3")

	id := func(name string) string {
		t.Helper()
		var n int64
		if err := s.db.QueryRow(t.Context(), `SELECT id FROM resources WHERE name = $1`, name).Scan(&n); err != nil {
			t.Fatal(name, err)
		}
		return fmt.Sprint(n)
	}
	s.want(v.do("GET", "/people/join", nil), 200, "The same as Football 2")
	s.want(v.do("POST", "/people/join", url.Values{}), 422, "Choose which ones are the same")
	join := url.Values{}
	ground := []string{id("Football 1"), id("Football 2"), id("Football 3")}
	for i, g := range ground {
		join.Set("same-"+id(fmt.Sprintf("Cricket %d", i+1)), g)
	}
	v.goesTo(v.do("POST", "/people/join", join), "/people?saved")
	s.wantNot(s.want(v.do("GET", day, nil), 200, "3 grounds in all. Each takes one booking at a time", "Ground 3"), "Join them")

	// Two cricket grounds and one football ground off.
	fID, cID := strings.TrimPrefix(football, "/services/"), strings.TrimPrefix(cricket, "/services/")
	turn := func(set string) string {
		t.Helper()
		return s.want(v.do("POST", "/calendar", url.Values{"date": {"2026-03-04"}, "set": {set}}), 303)
	}
	turn("off." + cID + "." + ground[0] + ".-1")
	turn("off." + cID + "." + ground[1] + ".-1")
	turn("off." + fID + "." + ground[2] + ".-1")
	s.want(v.do("GET", day, nil), 200, "2 of 3 open", "1 of 3 open", "Football: 2/3. Cricket: 1/3", "Wednesday, 11 March 2026. Football: 3. Cricket: 3")
	s.want(v.do("GET", day+"&by=place", nil), 200, "1 of 2 open")
	// Customers see what is left.
	s.want(s.get("/goal-box"+football+"?date=2026-03-04"), 200, "6:00 PM", "2 free")
	s.want(s.get("/goal-box"+cricket+"?date=2026-03-04"), 200, "1 free")

	// One time off, and a whole day; the times stay open for the next tap.
	w := v.do("POST", "/calendar", url.Values{"date": {"2026-03-04"}, "set": {"off." + fID + "." + ground[0] + ".1080"}})
	v.goesTo(w, "/calendar?date=2026-03-04&open="+fID+"-"+ground[0]+"#day-plan")
	s.want(s.get("/goal-box"+football+"?date=2026-03-04"), 200, "1 free")
	turn("off.0.0.-1")
	s.wantNot(s.want(s.get("/goal-box"+football+"?date=2026-03-04"), 200, "No free times on this day"), "6:00 PM")
	turn("on.0.0.-1")

	// Its own hours on a day that is closed.
	s.want(v.do("GET", "/calendar?date=2026-03-05", nil), 200, "Closed on Thursday")
	hours := url.Values{"date": {"2026-03-05"}, "service": {fID}, "from": {"15:00"}, "to": {"14:00"}}
	s.want(v.do("POST", "/calendar/hours", hours), 422, "Closing must be after opening")
	hours.Set("to", "17:00")
	v.do("POST", "/calendar/hours", hours)
	s.want(v.do("GET", "/calendar?date=2026-03-05", nil), 200, "3:00 PM to 5:00 PM", "This day has its own hours")
	v.do("POST", "/calendar/copy", url.Values{"date": {"2026-03-05"}, "to": {"weekday"}})
	s.want(v.do("GET", "/calendar?date=2026-03-26", nil), 200, "3:00 PM to 5:00 PM")
	hours.Set("weekly", "1")
	v.do("POST", "/calendar/hours", hours)
	s.want(v.do("GET", "/calendar?date=2026-03-05", nil), 200, "Closed on Thursday")

	// Next month can be planned; customers get it later.
	s.want(v.do("GET", "/calendar?date=2026-04-15", nil), 200, "Customers can book this day from Monday, 16 March")
	s.want(v.do("GET", "/calendar?date=2026-03-01", nil), 200, "This day is over")

	// Nonsense changes nothing.
	for _, bad := range []url.Values{
		{"date": {"2026-03-04"}, "set": {"off.1"}},
		{"date": {"2026-03-04"}, "set": {"off.999999.0.-1"}},
		{"date": {"soon"}, "set": {"off.0.0.-1"}},
		{"set": {"off.0.0.-1"}},
	} {
		s.want(v.do("POST", "/calendar", bad), 404)
	}
	s.want(v.do("POST", "/calendar", url.Values{"date": {"2026-03-01"}, "set": {"off.0.0.-1"}}), 422, "That day is over")

	// Another owner can't touch it.
	other, _ := s.owner("b@example.com", "Rahim")
	other.newService(service("one", "Haircut"))
	s.want(other.do("POST", "/calendar", url.Values{"date": {"2026-03-04"}, "set": {"off." + fID + ".0.-1"}}), 404)
	s.want(other.do("POST", "/people/join", url.Values{"same-" + ground[0]: {ground[1]}}), 422)
	if n := bookingtest.Count(t, s.db, `SELECT count(*) FROM day_offs`); n != 0 {
		t.Errorf("%d switches left", n)
	}
}

// Classes: a weekly one and a one-time session, switched off and on.
func TestCalendarClasses(t *testing.T) {
	s := newSite(t)
	v, p := s.owner("a@example.com", "Yoga House")
	svc := v.newService(service("group", "Yoga"))
	v.do("POST", svc+"/hours", url.Values{"first": {"1"}, "day": {"3", "4"}, "time": {"18:00", "18:00"}})
	v.do("POST", svc+"/sessions", url.Values{"date": {"2026-03-06"}, "time": {"15:00"}})
	id := strings.TrimPrefix(svc, "/services/")
	s.want(v.do("GET", "/calendar?date=2026-03-04", nil), 200, "Yoga", "1 time open", "Add a one-time session")

	// The first day after the booking window already has its times: they count once.
	s.want(v.do("GET", "/calendar?date=2026-04-02", nil), 200, "Customers can book this day from", `Thursday, 2 April 2026. Yoga: 1"`)

	// A one-time session can be switched off and on too.
	turn := func(on string) {
		t.Helper()
		s.want(v.do("POST", "/calendar", url.Values{"date": {"2026-03-06"}, "set": {on + "." + id + ".0.-1"}}), 303)
	}
	turn("off")
	s.wantNot(s.get("/"+p.Slug+svc+"?date=2026-03-06").Body.String(), "3:00 PM")
	s.want(v.do("GET", "/calendar?date=2026-03-06", nil), 200, "Off")
	s.want(v.do("POST", svc+"/sessions", url.Values{"date": {"2026-03-06"}, "time": {"19:00"}}), 422, "Switch it on in the calendar first")
	turn("on")
	s.want(s.get("/"+p.Slug+svc+"?date=2026-03-06"), 200, "3:00 PM")
}
