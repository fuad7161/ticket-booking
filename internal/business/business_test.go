package business

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/platform/phone"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *pgxpool.Pool
	q   *store.Queries
	svc *Service
}

func newEnv(t *testing.T) *env {
	t.Helper()
	t.Parallel()
	db := dbtest.New(t)
	clk := clock.NewFake(time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC))
	t.Cleanup(func() { bookingtest.AssertInvariants(t, db) })
	return &env{t, context.Background(), db, store.New(db), New(db, clk, schedule.NewGenerator(db, clk))}
}

func (e *env) account(email string) store.Account {
	e.t.Helper()
	a, err := e.q.CreateAccount(e.ctx, store.CreateAccountParams{Email: email, PasswordHash: "x"})
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func TestSlug(t *testing.T) {
	for in, want := range map[string]string{
		"Karim's Barber": "karims-barber", "  A & B -- Salon! ": "a-b-salon", "সেলুন": "", "Dr. Rahman": "dr-rahman",
	} {
		if got := Slug(in); got != want {
			t.Errorf("Slug(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestPlaces(t *testing.T) {
	seen := map[string]bool{}
	for _, p := range Places {
		if _, err := time.LoadLocation(p.Zone); err != nil || seen[p.Zone] {
			t.Errorf("%s: bad or repeated zone (%v)", p.Name, err)
		}
		seen[p.Zone] = true
		if _, err := phone.Parse(phone.Example(p.Region), p.Region); err != nil {
			t.Errorf("%s: the example number is not accepted", p.Name)
		}
	}
}

func TestCreate(t *testing.T) {
	e := newEnv(t)
	a := e.account("a@example.com")
	in := Input{Name: " Karim's  Barber ", Phone: "01711-000001", Zone: "Asia/Dhaka"}
	p, err := e.svc.Create(e.ctx, a.ID, in)
	if err != nil {
		t.Fatal(err)
	}
	if p.Slug != "karims-barber" || p.Name != "Karim's Barber" || p.Phone != "+8801711000001" || p.Currency != "BDT" {
		t.Errorf("got %+v", p)
	}
	if rs, _ := e.q.ListResources(e.ctx, p.ID); len(rs) != 1 {
		t.Errorf("%d people or places, want 1", len(rs))
	}
	again, err := e.svc.Create(e.ctx, a.ID, Input{Name: "Other", Phone: in.Phone, Zone: in.Zone})
	if err != nil || again.ID != p.ID {
		t.Errorf("second try: %+v, %v", again, err)
	}

	b := e.account("b@example.com")
	for _, c := range []struct {
		field string
		in    Input
	}{
		{"link", in}, // taken
		{"link", Input{Name: "Login", Phone: in.Phone, Zone: in.Zone}},
		{"link", Input{Name: "সেলুন", Phone: in.Phone, Zone: in.Zone}},
		{"link", Input{Name: "x", Link: "no spaces", Phone: in.Phone, Zone: in.Zone}},
		{"name", Input{Link: "fine", Phone: in.Phone, Zone: in.Zone}},
		{"phone", Input{Name: "Fine", Phone: "123", Zone: in.Zone}},
		{"zone", Input{Name: "Fine", Phone: "+8801711000001", Zone: "Mars/Base"}},
	} {
		_, err := e.svc.Create(e.ctx, b.ID, c.in)
		var v Invalid
		if !errors.As(err, &v) || v[c.field].Empty() || len(v) != 1 {
			t.Errorf("%+v: got %v, want a problem with %q only", c.in, err, c.field)
		}
	}
}

func TestCreateWithPeople(t *testing.T) {
	e := newEnv(t)
	in := Input{Name: "Goal Box", Phone: "01711-000001", Zone: "Asia/Dhaka", Type: "turf", People: " Turf A,Turf  B,\n, "}
	p, err := e.svc.Create(e.ctx, e.account("a@example.com").ID, in)
	if err != nil {
		t.Fatal(err)
	}
	rs, _ := e.q.ListResources(e.ctx, p.ID)
	if p.BusinessType != "turf" || len(rs) != 2 || rs[0].Name != "Turf A" || rs[1].Name != "Turf B" {
		t.Errorf("type %q, people %+v", p.BusinessType, rs)
	}
	in.Link, in.People = "goal-box-2", "Turf A, turf a"
	_, err = e.svc.Create(e.ctx, e.account("b@example.com").ID, in)
	wantInvalid(t, err, "people")
	in.Type, in.People = "spaceship", ""
	p, err = e.svc.Create(e.ctx, e.account("c@example.com").ID, in)
	if err != nil || p.BusinessType != "other" {
		t.Errorf("unknown type: %q, %v", p.BusinessType, err)
	}
}
