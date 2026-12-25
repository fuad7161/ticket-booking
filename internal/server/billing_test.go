package server

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"bookingapp/internal/billing"
	"bookingapp/internal/store"
)

// newPaidSite is a site where owners have to pay.
func newPaidSite(t *testing.T) *site {
	s := newSite(t)
	s.deps.Billing = &billing.Service{DB: s.db, Clock: s.clk, Log: s.deps.Logger, PayTo: "01711-999999 (bKash)", Price: 20000}
	s.h = New(s.deps)
	return s
}

func (s *site) business(slug string) store.Provider {
	s.t.Helper()
	p, err := store.New(s.db).GetProviderBySlug(s.t.Context(), slug)
	if err != nil {
		s.t.Fatal(err)
	}
	return p
}

func payment(ref string) url.Values { return url.Values{"months": {"1"}, "reference": {ref}} }

// confirmLast is the operator confirming a business's newest payment.
func (s *site) confirmLast(id int64) {
	s.t.Helper()
	pays, err := store.New(s.db).ListSubscriptionPayments(s.t.Context(), id)
	if err != nil || len(pays) == 0 {
		s.t.Fatalf("no payment: %v", err)
	}
	if _, err := s.deps.Billing.Confirm(s.t.Context(), pays[0].ID); err != nil {
		s.t.Fatal(err)
	}
}

func TestFirstBusinessIsFreeThenPays(t *testing.T) {
	s := newPaidSite(t)
	v, p := s.owner("a@example.com", "Rahim Yoga")
	v.newService(service("one", "Class"))
	s.want(s.get("/"), 200, "What does it cost?", "BDT 200 a month")
	s.want(v.do("GET", "/business/subscription", nil), 200, "Free until 2 June 2026", "01711-999999", "BDT 600")
	s.wantNot(v.do("GET", "/dashboard", nil).Body.String(), "/business/subscription\" class=\"mb-5")
	s.want(s.get("/"+p.Slug), 200, "Class")

	again := func() { v.do("POST", "/login", creds("a@example.com", "long enough")) } // a login lasts 30 days
	s.clk.Set(now0.AddDate(0, 3, -10))
	again()
	s.want(v.do("GET", "/dashboard", nil), 200, "Pay now to keep your page open.")
	s.clk.Set(now0.AddDate(0, 3, 6)) // the week after
	s.want(v.do("GET", "/dashboard", nil), 200, "The page closes on 9 June 2026.")
	s.want(s.get("/"+p.Slug), 200, "Class")

	s.clk.Set(now0.AddDate(0, 3, 7))
	s.wantNot(s.want(s.get("/"+p.Slug), 200, "Online booking is closed right now", "Find my booking"), "Class")
	var svc int64
	if err := s.db.QueryRow(t.Context(), `SELECT id FROM services WHERE provider_id = $1`, p.ID).Scan(&svc); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"", "/book"} {
		s.want(s.get(fmt.Sprintf("/%s/services/%d%s", p.Slug, svc, path)), 404, "Online booking is closed")
	}
	s.want(s.send("POST", fmt.Sprintf("/%s/services/%d/book", p.Slug, svc), url.Values{}, false), 404, "Online booking is closed")
	s.want(s.get("/"+p.Slug+"/find"), 200)
	s.want(v.do("GET", "/dashboard", nil), 200) // the owner still sees the bookings
	v.goesTo(v.do("GET", "/bookings/new", nil), "/business/subscription")
	v.goesTo(v.do("POST", "/bookings/new", url.Values{}), "/business/subscription")

	s.want(v.do("POST", "/business/subscription", payment("??")), 422, "Enter the transaction ID", `value="??"`)
	v.goesTo(v.do("POST", "/business/subscription", payment("9bc4xk72lm")), "/business/subscription")
	s.want(v.do("GET", "/business/subscription", nil), 200, "checking your payment", "9BC4XK72LM")
	if !strings.Contains(s.logs.String(), "is waiting to be checked") {
		t.Error("the operator isn't told")
	}
	s.want(s.get("/"+p.Slug), 200, "Online booking is closed right now")
	s.confirmLast(p.ID)
	s.want(s.get("/"+p.Slug), 200, "Class")
	s.want(v.do("GET", "/business/subscription", nil), 200, "Paid until 9 July 2026")
}

func TestSecondBusinessPaysFirst(t *testing.T) {
	s := newPaidSite(t)
	v, yoga := s.owner("a@example.com", "Rahim Yoga")
	s.want(v.do("GET", "/businesses", nil), 200, "Rahim Yoga", "Add another business", "BDT 200")
	s.want(v.do("GET", "/businesses/new", nil), 200, "/businesses/new?type=turf")
	s.want(v.do("GET", "/businesses/new?type=turf", nil), 200, `action="/businesses/new"`, "from the start")
	s.want(v.do("POST", "/businesses/new", about("", "x1")), 422, `action="/businesses/new"`)
	form := about("Rahim Turf", "rahim-turf")
	form.Set("type", "turf")
	v.goesTo(v.do("POST", "/businesses/new", form), "/business/subscription?new")
	v.goesTo(v.do("POST", "/businesses/new", form), "/business/subscription?new") // double tap
	turf := s.business("rahim-turf")
	if turf.Plan != billing.Unpaid || turf.BusinessType != "turf" {
		t.Fatalf("got %+v", turf)
	}
	s.want(v.do("GET", "/business/subscription", nil), 200, "Rahim Turf", "Closed until you pay")
	s.want(s.get("/rahim-turf"), 200, "Online booking is closed right now")
	v.goesTo(v.do("POST", "/businesses/new", about("Third", "third-one")), "/businesses")
	s.wantNot(s.want(v.do("GET", "/businesses", nil), 200, "Pay for Rahim Turf first"), "Add another business")

	// It can be set up meanwhile, and says what is left.
	v.newService(service("one", "Football"))
	v.goesTo(v.do("GET", "/setup", nil), "/dashboard")
	v.do("POST", "/business/subscription", payment("TURF123456"))
	s.confirmLast(turf.ID)
	s.want(s.get("/rahim-turf"), 200, "Football")
	if p := s.business(yoga.Slug); p.Plan != billing.Trial {
		t.Errorf("the first business changed: %+v", p)
	}

	// Each browser has its own open business, and a new login the first one.
	phone := &visitor{site: s}
	phone.do("POST", "/login", creds("a@example.com", "long enough"))
	s.want(phone.do("GET", "/business", nil), 200, `value="Rahim Yoga"`)
	s.want(v.do("GET", "/business", nil), 200, `value="Rahim Turf"`)
	phone.goesTo(phone.do("GET", fmt.Sprintf("/business?business=%d&saved=", turf.ID), nil), "/business?saved=")
	s.want(phone.do("GET", "/business", nil), 200, `value="Rahim Turf"`, fmt.Sprintf(`data-business="%d"`, turf.ID))

	// A form from the other business's tab is refused.
	old := url.Values{"name": {"Wrong"}, "phone": {"01711-000009"}, "open_business": {fmt.Sprint(yoga.ID)}}
	s.want(phone.do("POST", "/business", old), http.StatusConflict, "Nothing was changed")
	if s.business("rahim-turf").Name != "Rahim Turf" {
		t.Error("the wrong business was changed")
	}

	// Someone else's can't be opened.
	thief, own := s.owner("b@example.com", "Other Shop")
	thief.goesTo(thief.do("GET", fmt.Sprintf("/business?business=%d", turf.ID), nil), "/business")
	s.want(thief.do("GET", "/business", nil), 200, `value="Other Shop"`)
	if own.ID == turf.ID {
		t.Fatal("same business")
	}

	// Turning the account off closes both.
	if err := s.auth.SetDisabled(t.Context(), "a@example.com", true); err != nil {
		t.Fatal(err)
	}
	for _, slug := range []string{yoga.Slug, "rahim-turf"} {
		s.want(s.get("/"+slug), 404)
	}
}

func TestNobodyPaysWhenOff(t *testing.T) {
	s := newSite(t)
	v, p := s.owner("a@example.com", "Rahim Yoga")
	s.clk.Set(now0.AddDate(1, 0, 0))
	s.wantNot(s.want(s.get("/"+p.Slug), 200), "closed right now")
	s.wantNot(s.get("/").Body.String(), "What does it cost?")
	v.do("POST", "/login", creds("a@example.com", "long enough"))
	s.wantNot(s.want(v.do("GET", "/more", nil), 200), "Subscription", "Your businesses")
	s.want(v.do("GET", "/business/subscription", nil), 404)
	v.goesTo(v.do("GET", "/businesses/new", nil), "/dashboard")
}
