package server

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/store"
)

// visitor is one browser: it keeps its cookie.
type visitor struct {
	*site
	cookie *http.Cookie
}

func (v *visitor) do(method, path string, form url.Values) *httptest.ResponseRecorder {
	v.t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if v.cookie != nil {
		r.AddCookie(v.cookie)
	}
	w := httptest.NewRecorder()
	v.h.ServeHTTP(w, r)
	for _, c := range w.Result().Cookies() {
		if c.MaxAge < 0 {
			v.cookie = nil
		} else {
			v.cookie = c
		}
	}
	return w
}

func (v *visitor) goesTo(w *httptest.ResponseRecorder, path string) {
	v.t.Helper()
	if w.Code != http.StatusSeeOther || w.Header().Get("Location") != path {
		v.t.Fatalf("got %d to %q, want a redirect to %q\n%s", w.Code, w.Header().Get("Location"), path, w.Body)
	}
}

func creds(email, password string) url.Values {
	return url.Values{"email": {email}, "password": {password}}
}

func about(name, link string) url.Values {
	return url.Values{"name": {name}, "link": {link}, "phone": {"01711-000009"}, "zone": {"Asia/Dhaka"}}
}

func TestOwnerSignsUp(t *testing.T) {
	s := newSite(t)
	v := &visitor{site: s}
	for path, to := range map[string]string{"/dashboard": "/login", "/setup": "/login", "/bookings/7": "/login?next=%2Fbookings%2F7", "/bookings?q=a": "/login?next=%2Fbookings%3Fq%3Da"} {
		v.goesTo(v.do("GET", path, nil), to)
	}
	s.want(v.do("GET", "/signup", nil), 200, "Create your booking page")
	s.want(v.do("POST", "/signup", creds("junk", "long enough")), 422, "name@example.com", `value="junk"`)
	body := s.want(v.do("POST", "/signup", creds("new@example.com", "short")), 422, "at least 8 characters")
	s.wantNot(body, `value="short"`)

	v.goesTo(v.do("POST", "/signup", creds("new@example.com", "long enough")), "/setup")
	if c := v.cookie; !c.HttpOnly || c.SameSite != http.SameSiteLaxMode {
		t.Errorf("unsafe cookie %+v", c)
	}
	v.goesTo(v.do("GET", "/dashboard", nil), "/setup")
	v.goesTo(v.do("GET", "/login", nil), "/dashboard")
	s.want(v.do("GET", "/setup", nil), 200, "What do you run?", "Football turf", "Yoga", "Gym", "Dance")
	s.want(v.do("GET", "/setup?type=other", nil), 200, "Bangladesh", "book.example/")
	s.want(v.do("POST", "/setup", about("Salon", s.p.Provider.Slug)), 422, "already uses that link", `value="Salon"`)
	s.want(v.do("POST", "/setup", about("Salon", "login")), 422, "Try another one")
	v.goesTo(v.do("POST", "/setup", about("Nadia's Salon", "")), "/services/new")
	v.goesTo(v.do("GET", "/dashboard", nil), "/services/new") // back to where it was left
	w := v.do("GET", "/more", nil)
	s.want(w, 200, "Nadia&#39;s Salon", "/nadias-salon", "new@example.com", "Log out")
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Error("an owner page may be cached")
	}
	v.goesTo(v.do("GET", "/setup", nil), "/dashboard")
	s.want(s.get("/nadias-salon"), 200, "Nadia&#39;s Salon")

	other := &visitor{site: s}
	s.want(other.do("POST", "/signup", creds("NEW@example.com", "long enough")), 422, "Log in instead")

	old := *v
	v.goesTo(v.do("POST", "/logout", nil), "/login?out")
	s.want(v.do("GET", "/login?out", nil), 200, "logged out")
	old.goesTo(old.do("GET", "/dashboard", nil), "/login")
	s.want(v.do("POST", "/login", creds("new@example.com", "wrong pass")), 422, "Wrong email or password")
	v.goesTo(v.do("POST", "/login", creds("new@example.com", "long enough")), "/dashboard")
	if strings.Contains(s.logs.String(), "long enough") || strings.Contains(s.logs.String(), v.cookie.Value) {
		t.Error("a password or session is in the logs")
	}
}

func TestOwnerChangesPassword(t *testing.T) {
	s := newSite(t)
	v := &visitor{site: s}
	v.do("POST", "/signup", creds("a@example.com", "first pass"))
	phone := &visitor{site: s}
	phone.goesTo(phone.do("POST", "/login", creds("a@example.com", "first pass")), "/dashboard")
	form := func(current, next string) url.Values {
		return url.Values{"current": {current}, "password": {next}}
	}
	s.want(v.do("GET", "/account", nil), 200, "a@example.com") // works before setup too
	s.want(v.do("POST", "/account/password", form("nope", "second pass")), 422, "current password")
	s.want(v.do("POST", "/account/password", form("first pass", "x")), 422, "at least 8")
	v.goesTo(v.do("POST", "/account/password", form("first pass", "second pass")), "/account?changed")
	s.want(v.do("GET", "/account?changed", nil), 200, "Password changed")
	phone.goesTo(phone.do("GET", "/account", nil), "/login?next=%2Faccount")

	// Logging in goes on to the page that was asked for, on this site only.
	for next, to := range map[string]string{
		"/account": "/account", "/bookings?q=a": "/bookings?q=a", "": "/dashboard", "https://evil.example": "/dashboard",
		"//evil.example": "/dashboard", `/\evil.example`: "/dashboard", "evil": "/dashboard", "/%2f/evil.example": "/%2f/evil.example",
	} {
		form := creds("a@example.com", "second pass")
		form.Set("next", next)
		again := &visitor{site: s}
		again.goesTo(again.do("POST", "/login", form), to)
	}
}

func TestLoginLimit(t *testing.T) {
	s := newSite(t)
	v := &visitor{site: s}
	v.do("POST", "/signup", creds("a@example.com", "first pass"))
	guess := &visitor{site: s}
	for range 10 {
		s.want(guess.do("POST", "/login", creds("a@example.com", "bad guess")), 422)
	}
	s.want(guess.do("POST", "/login", creds("A@example.com", "first pass")), 429, "wait 15 minutes")
	s.want(guess.do("POST", "/signup", url.Values{"email": {"bot@example.com"}, "password": {"long enough"}, "website": {"x"}}), 429)
}

// owner signs up and sets up a business.
func (s *site) owner(email, name string) (*visitor, store.Provider) {
	s.t.Helper()
	v := &visitor{site: s}
	v.goesTo(v.do("POST", "/signup", creds(email, "long enough")), "/setup")
	v.goesTo(v.do("POST", "/setup", about(name, "")), "/services/new")
	var p store.Provider
	if err := s.db.QueryRow(s.t.Context(), `SELECT p.id, p.slug FROM providers p JOIN accounts a ON a.provider_id = p.id WHERE a.email = $1`, email).Scan(&p.ID, &p.Slug); err != nil {
		s.t.Fatal(err)
	}
	return v, p
}

func service(kind, name string, extra ...string) url.Values {
	f := url.Values{
		"kind": {kind}, "was": {kind}, "name": {name}, "minutes": {"60"}, "price": {"500"}, "buffer": {"0"},
		"notice": {"120"}, "advance": {"30"}, "cutoff": {"1440"}, "spots": {"20"}, "max": {"5"},
	}
	for i := 0; i < len(extra); i += 2 {
		f[extra[i]] = []string{extra[i+1]}
	}
	return f
}

func (v *visitor) newService(form url.Values) string {
	v.t.Helper()
	w := v.do("POST", "/services/new", form)
	v.want(w, http.StatusSeeOther)
	path, found := strings.CutSuffix(w.Header().Get("Location"), "/hours?first=1")
	if !found {
		v.t.Fatalf("went to %q", w.Header().Get("Location"))
	}
	return path
}

// From an empty account to a customer's booking, then the changes around it.
func TestOwnerJourney(t *testing.T) {
	s := newSite(t)
	v, p := s.owner("a@example.com", "Rahim Salon")
	v.goesTo(v.do("GET", "/dashboard", nil), "/services/new")
	s.wantNot(s.want(v.do("GET", "/services/new", nil), 200, "Appointments", "Classes or events", "Step 3 of 5"), `class="tabs"`)
	s.want(v.do("GET", "/services/new?kind=one", nil), 200, "Price (BDT)")
	s.want(v.do("POST", "/services/new", service("one", "", "price", "abc")), 422, "Enter a name", `value="abc"`)
	svc := v.newService(service("one", "Haircut"))
	body := s.want(v.do("GET", svc+"/hours?first=1", nil), 200, "Saturday", "Step 4 of 5")
	s.wantNot(body, "Everyone", `class="tabs"`)
	s.want(v.do("GET", "/dashboard", nil), 200, "Set when you&#39;re open", svc+"/hours?first=1")
	s.wantNot(s.want(v.do("GET", "/share?new", nil), 200, "Almost there"), "live!")
	s.want(v.do("POST", svc+"/hours", url.Values{"first": {"1"}}), 422, "at least one day")
	s.want(v.do("POST", svc+"/hours", url.Values{"open-3": {"1"}, "from-3": {"12:00"}, "to-3": {"10:00"}}), 422, "closing must be after opening", `value="12:00"`)
	// Wednesday 10-12, and 22:00 to midnight.
	hours := url.Values{"first": {"1"}, "open-3": {"1"}, "from-3": {"10:00"}, "to-3": {"12:00"}, "from2-3": {"22:00"}, "to2-3": {"00:00"}}
	v.goesTo(v.do("POST", svc+"/hours", hours), "/share?new")
	s.want(v.do("GET", "/share?new", nil), 200, "live!", "book.example/rahim-salon", "wa.me")
	s.want(v.do("GET", "/share/poster", nil), 200, "Scan to book", "<path")
	s.want(v.do("GET", svc+"/hours", nil), 200, `value="22:00"`, `value="00:00"`)
	s.wantNot(s.want(v.do("GET", "/dashboard", nil), 200), "Set when you&#39;re open")

	// A second service is not a step of the setup.
	s.wantNot(s.want(v.do("GET", "/services/new?kind=one", nil), 200, `class="tabs"`), "Step 3")
	second := v.newService(service("one", "Shave"))
	s.wantNot(s.want(v.do("GET", second+"/hours?first=1", nil), 200, `class="tabs"`), "Step 4")
	v.goesTo(v.do("POST", second+"/hours", url.Values{"first": {"1"}, "open-1": {"1"}, "from-1": {"10:00"}, "to-1": {"11:00"}}), "/services?added")
	v.goesTo(v.do("POST", second+"/archive", url.Values{"hide": {"1"}}), "/services")

	public := "/" + p.Slug + svc
	s.want(s.get(public), 200, "10:00 AM", "11:00 PM")
	var slotID int64
	at := time.Date(2026, 3, 4, 4, 0, 0, 0, time.UTC) // Wed 10:00 in Dhaka
	if err := s.db.QueryRow(t.Context(), `SELECT id FROM slots WHERE provider_id = $1 AND start_time = $2`, p.ID, at).Scan(&slotID); err != nil {
		t.Fatal(err)
	}
	s.want(s.send("POST", public+"/book", details(store.Slot{ID: slotID}), false), 303)

	// The booking blocks time off, and is listed once the hours change.
	s.want(v.do("POST", "/time-off", url.Values{"from": {"2026-03-04"}}), 422, "Customers have booked then", "Rahim Uddin", "wa.me/8801711000001")
	s.want(v.do("GET", svc, nil), 200, "1 upcoming booking stays booked")
	v.goesTo(v.do("POST", svc+"/hours", url.Values{"open-4": {"1"}, "from-4": {"10:00"}, "to-4": {"12:00"}}), svc+"/hours?saved")
	s.want(v.do("GET", "/dashboard", nil), 200, "Bookings outside your open hours", "Rahim Uddin")

	v.goesTo(v.do("POST", "/time-off", url.Values{"from": {"2026-03-05"}, "to": {"2026-03-06"}, "note": {"Eid"}}), "/time-off?saved")
	s.want(v.do("GET", "/time-off", nil), 200, "Thu, 5 Mar 2026 to Fri, 6 Mar 2026", "Eid")
	s.wantNot(s.want(s.get(public), 200), "Thursday, 5 March")
	s.want(v.do("POST", "/time-off", url.Values{"from": {"2026-03-05"}}), 422, "already have time off")
	s.want(v.do("POST", "/time-off", url.Values{"from": {"2026-03-05"}, "to": {"2026-03-01"}}), 422, "after the first day")

	v.goesTo(v.do("POST", svc+"/archive", url.Values{"hide": {"1"}}), "/services")
	s.want(v.do("GET", "/services", nil), 200, "Hidden")
	s.want(s.get(public), 404)
	v.goesTo(v.do("POST", svc+"/archive", url.Values{"hide": {"0"}}), "/services")
	s.want(s.get(public), 200)

	v.goesTo(v.do("POST", "/business", url.Values{"name": {"Rahim & Sons"}, "phone": {"01711-000010"}}), "/business?saved")
	s.want(s.get("/"+p.Slug), 200, "Rahim &amp; Sons", "tel:+8801711000010")
}

func TestOwnerPeople(t *testing.T) {
	s := newSite(t)
	v, p := s.owner("a@example.com", "Rahim")
	svc := v.newService(service("one", "Haircut"))
	v.do("POST", svc+"/hours", url.Values{"open-3": {"1"}, "from-3": {"10:00"}, "to-3": {"12:00"}})
	s.wantNot(s.want(v.do("GET", svc, nil), 200), "Which people and places?")
	s.want(v.do("POST", "/people", url.Values{"name": {"rahim"}}), 422, "You already have")
	v.goesTo(v.do("POST", "/people", url.Values{"name": {"Sumon"}}), "/people?saved")
	s.want(s.get("/"+p.Slug+svc), 200, "Any available", "Sumon")
	s.want(v.do("GET", "/people", nil), 200, "its own name")
	if body := s.want(v.do("GET", "/services/new?kind=group", nil), 200, "Sumon"); strings.Count(body, `name="person"`) != 2 || strings.Count(body, "checked") != 1 {
		t.Error("a new class should start with one person ticked")
	}
	s.want(v.do("GET", svc, nil), 200, "Which people and places?")
	s.want(v.do("POST", svc, service("one", "Haircut")), 422, "Choose at least one")

	var sumon int64
	if err := s.db.QueryRow(t.Context(), `SELECT id FROM resources WHERE name = 'Sumon'`).Scan(&sumon); err != nil {
		t.Fatal(err)
	}
	who := fmt.Sprint(sumon)
	s.want(v.do("GET", svc+"/hours?who="+who, nil), 200, "Sumon follows everyone")
	v.goesTo(v.do("POST", svc+"/hours", url.Values{"who": {who}, "open-4": {"1"}, "from-4": {"10:00"}, "to-4": {"12:00"}}), svc+"/hours?who="+who+"&saved")
	s.want(v.do("GET", svc+"/hours?who="+who, nil), 200, "Use everyone")
	if n := bookingtest.Count(t, s.db, `SELECT count(DISTINCT extract(dow FROM start_time)) FROM slots WHERE resource_id = $1 AND status = 'open'`, sumon); n != 1 {
		t.Errorf("Sumon works %d weekdays, want 1", n)
	}
	v.goesTo(v.do("POST", svc+"/hours", url.Values{"who": {who}, "same": {"1"}}), svc+"/hours?who="+who+"&saved")
	v.goesTo(v.do("POST", "/people/"+who+"/archive", url.Values{"hide": {"1"}}), "/people?saved")
	s.wantNot(s.want(s.get("/"+p.Slug+svc), 200), "Any available")
	s.want(v.do("GET", "/people", nil), 200, "Bring back")
}

func TestOwnerClasses(t *testing.T) {
	s := newSite(t)
	v, p := s.owner("a@example.com", "Yoga House")
	s.want(v.do("POST", "/services/new", service("group", "Yoga", "max", "50")), 422, "more than the 20")
	svc := v.newService(service("group", "Yoga"))
	s.want(v.do("POST", svc+"/hours", url.Values{"first": {"1"}}), 422, "at least one session")
	v.goesTo(v.do("POST", svc+"/hours", url.Values{"first": {"1"}, "day": {"2", "4", "6"}, "time": {"18:00", "18:00", ""}}), "/share?new")
	s.want(s.get("/"+p.Slug+svc), 200, "6:00 PM", "20 spots left")
	one := url.Values{"date": {"2026-03-06"}, "time": {"15:00"}}
	v.goesTo(v.do("POST", svc+"/sessions", one), svc+"/hours?saved")
	s.want(v.do("POST", svc+"/sessions", one), 422, "already a session")
	s.want(v.do("POST", svc+"/sessions", url.Values{}), 422, "Enter a date")
	s.want(v.do("GET", svc+"/hours", nil), 200, "Fri, 6 Mar 2026 at 3:00 PM", "0 of 20 booked")
	var id int64
	if err := s.db.QueryRow(t.Context(), `SELECT id FROM slots WHERE origin = 'manual'`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	v.goesTo(v.do("POST", fmt.Sprintf("%s/sessions/%d/remove", svc, id), nil), svc+"/hours?saved")
	s.wantNot(s.want(v.do("GET", svc+"/hours", nil), 200), "6 Mar 2026")

	// Switching kinds starts from the usual values and asks to check times.
	form := service("one", "Yoga")
	form.Set("was", "group")
	v.goesTo(v.do("POST", svc, form), svc+"/hours?saved")
	s.want(v.do("GET", svc+"/hours", nil), 200, "Open hours")
	if n := bookingtest.Count(t, s.db, `SELECT count(*) FROM slots WHERE status = 'open' AND capacity <> 1`); n != 0 {
		t.Errorf("%d times still take a group", n)
	}
}

// Every owner page and action must refuse another business's data.
func TestOwnersAreSeparate(t *testing.T) {
	s := newSite(t)
	a, _ := s.owner("a@example.com", "First")
	svc := a.newService(service("group", "Yoga"))
	a.do("POST", svc+"/sessions", url.Values{"date": {"2026-03-06"}, "time": {"15:00"}})
	a.goesTo(a.do("POST", "/time-off", url.Values{"from": {"2026-03-10"}}), "/time-off?saved")
	var slot, person, off int64
	if err := s.db.QueryRow(t.Context(), `SELECT s.id, s.resource_id, b.id FROM slots s, busy_blocks b WHERE s.origin = 'manual' AND b.kind = 'time_off'`).Scan(&slot, &person, &off); err != nil {
		t.Fatal(err)
	}
	b, _ := s.owner("b@example.com", "Second")
	for _, path := range []string{svc, svc + "/hours", "/services/999999", "/services/abc"} {
		s.want(b.do("GET", path, nil), 404)
	}
	posts := map[string]url.Values{
		svc: service("group", "Mine now"), svc + "/archive": {"hide": {"1"}}, svc + "/hours": {"day": {"2"}, "time": {"10:00"}},
		svc + "/sessions": {"date": {"2026-03-07"}, "time": {"15:00"}},
		fmt.Sprintf("%s/sessions/%d/remove", svc, slot): nil,
		fmt.Sprintf("/people/%d", person):               {"name": {"Mine now"}},
		fmt.Sprintf("/people/%d/archive", person):       {"hide": {"0"}},
	}
	for path, form := range posts {
		if w := b.do("POST", path, form); w.Code != 404 {
			t.Errorf("POST %s: %d, want 404", path, w.Code)
		}
		if w := (&visitor{site: s}).do("POST", path, form); w.Code != 303 || w.Header().Get("Location") != "/login" {
			t.Errorf("POST %s logged out: %d", path, w.Code)
		}
	}
	b.do("POST", fmt.Sprintf("/time-off/%d/remove", off), nil)
	s.wantNot(s.want(b.do("GET", "/time-off", nil), 200), "10 Mar 2026")
	s.want(a.do("GET", "/time-off", nil), 200, "10 Mar 2026")
	s.wantNot(s.want(a.do("GET", "/services", nil), 200, "Yoga"), "Mine now")
}

// A turf with 2 football grounds and 5 badminton courts, from its forms.
func TestOwnerTurf(t *testing.T) {
	s := newSite(t)
	v := &visitor{site: s}
	v.do("POST", "/signup", creds("a@example.com", "long enough"))
	s.wantNot(s.want(v.do("GET", "/setup?type=turf", nil), 200, "Turf name"), `name="people"`)
	form := about("Goal Box", "")
	form.Set("type", "turf")
	v.goesTo(v.do("POST", "/setup", form), "/services/new")
	body := s.want(v.do("GET", "/services/new", nil), 200, "New game", "Which game?", "How long is one booking?", "Price for one booking (BDT)", "How many grounds for this game?")
	s.want(v.do("GET", "/more", nil), 200, "Games")
	s.wantNot(body, "Spots", "session?", "What do you offer?", "I already have")
	s.wantNot(s.want(v.do("GET", "/services/new?kind=group", nil), 200, "New group session", "How many people can join?"), "How many grounds")
	for _, bad := range []string{"", "0", "two", "99"} {
		s.want(v.do("POST", "/services/new", service("one", "Football", "count", bad)), 422, "up to 50", `value="`+bad+`"`)
	}
	football := v.newService(service("one", "Football", "count", "2"))
	s.want(v.do("GET", football+"/hours?first=1", nil), 200, `value="08:00"`, `value="23:00"`)
	v.goesTo(v.do("POST", football+"/hours", url.Values{"first": {"1"}, "open-3": {"1"}, "from-3": {"08:00"}, "to-3": {"23:00"}}), "/share?new")
	s.want(s.get("/goal-box"+football), 200, "Any available", "Football 1", "Football 2")

	body = s.want(v.do("GET", "/services/new", nil), 200, "New grounds", "Grounds I already have", "Football 1")
	s.want(v.do("POST", "/services/new", service("one", "Cricket", "where", "have", "count", "1")), 422, "Choose at least one", `value="have" checked`)
	badminton := v.newService(service("one", "Badminton", "where", "new", "count", "5"))
	page := s.want(s.get("/goal-box"+badminton), 200, "Badminton 1", "Badminton 5")
	s.wantNot(page, "Badminton 6", "Football")
	ground := regexp.MustCompile(`name="person" value="(\d+)"`).FindStringSubmatch(body)[1]
	cricket := v.newService(service("one", "Cricket", "where", "have", "count", "1", "person", ground))
	if n := bookingtest.Count(t, s.db, `SELECT count(*) FROM resources`); n != 8 { // 7 + the test's own business
		t.Errorf("%d grounds, want 8", n)
	}

	// Football on ground 1 takes that ground from cricket too.
	at := time.Date(2026, 3, 4, 4, 0, 0, 0, time.UTC)
	slot := func(svc string) (id int64) {
		if err := s.db.QueryRow(t.Context(), `SELECT id FROM slots WHERE service_id = $1 AND resource_id = $2 AND start_time = $3`, strings.TrimPrefix(svc, "/services/"), ground, at).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	s.want(s.send("POST", "/goal-box"+football+"/book", details(store.Slot{ID: slot(football)}), false), 303)
	s.want(s.send("POST", "/goal-box"+cricket+"/book", details(store.Slot{ID: slot(cricket)}), false), 422)

	s.want(v.do("GET", football, nil), 200, "Which grounds?", "Add more grounds?")
}

func TestOwnerWordsPerType(t *testing.T) {
	s := newSite(t)
	for kind, words := range map[string][]string{
		"barber": {"New service", "Haircut", "How many barbers do you have?"}, "doctor": {"New visit", "Visit fee (BDT)", "How many doctors do you have?"},
		"gym": {"New class", "Strength training"}, "dentist": {"New visit", "How many dentists do you have?"}, "badminton": {"New game", "How many courts for this game?"},
		"yoga":  {"New class", "How many people can join?", "How many people can one customer book for?"},
		"event": {"New event", "Ticket price (BDT)", "How many tickets?"},
		"tutor": {"New lesson", "How many teachers do you have?"}, "room": {"New service", "What is it for?", "How many rooms for this?"},
	} {
		v := &visitor{site: s}
		v.do("POST", "/signup", creds(kind+"@example.com", "long enough"))
		form := about("The "+kind, "")
		form.Set("type", kind)
		v.goesTo(v.do("POST", "/setup", form), "/services/new")
		s.want(v.do("GET", "/services/new", nil), 200, words...)
		s.wantNot(s.want(v.do("GET", "/services", nil), 200), "a event")
		// Changing the type changes the words only.
		v.goesTo(v.do("POST", "/business", url.Values{"name": {"X"}, "phone": {"01711-000010"}, "type": {"turf"}}), "/business?saved")
		s.want(v.do("GET", "/services", nil), 200, "Add a game")
	}
}
