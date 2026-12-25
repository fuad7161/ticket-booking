package billing

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/store"
)

var start = time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC)

func day(n int) time.Time { return start.AddDate(0, 0, n) }

func TestCheck(t *testing.T) {
	until := start
	on := func(at time.Time) *Service { return &Service{PayTo: "017", Clock: clock.NewFake(at)} }
	trial := store.Provider{Plan: Trial, OpenUntil: &until}
	for name, c := range map[string]struct {
		s               *Service
		p               store.Provider
		open, due, late bool
	}{
		"off":           {&Service{Clock: clock.NewFake(day(99))}, trial, true, false, false},
		"no service":    {nil, trial, true, false, false},
		"demo":          {on(day(99)), store.Provider{Plan: None}, true, false, false},
		"extra, unpaid": {on(start), store.Provider{Plan: Unpaid}, false, true, false},
		"long to go":    {on(day(-15)), trial, true, false, false},
		"ends soon":     {on(day(-14)), trial, true, true, false},
		"just ended":    {on(start), trial, true, true, true},
		"end of grace":  {on(day(7).Add(-time.Second)), trial, true, true, true},
		"closed":        {on(day(7)), trial, false, true, true},
	} {
		if got := c.s.Check(c.p); got.Open != c.open || got.Due != c.due || got.Late != c.late {
			t.Errorf("%s: got %+v", name, got)
		}
	}
}

func TestExtend(t *testing.T) {
	until := start
	for name, c := range map[string]struct {
		until     *time.Time
		paid, now time.Time
		want      time.Time
	}{
		"early loses nothing":               {&until, day(-30), day(-29), start.AddDate(0, 1, 0)},
		"late still counts from the end":    {&until, day(3), day(4), start.AddDate(0, 1, 0)},
		"paid in time, checked after close": {&until, day(6), day(9), start.AddDate(0, 1, 0)},
		"after it closed":                   {&until, day(20), day(21), day(21).AddDate(0, 1, 0)},
		"first payment":                     {nil, day(0), day(2), day(2).AddDate(0, 1, 0)},
	} {
		if got := extend(c.until, c.paid, c.now, 1); !got.Equal(c.want) {
			t.Errorf("%s: got %s, want %s", name, got, c.want)
		}
	}
}

func TestPayments(t *testing.T) {
	t.Parallel()
	ctx, db, clk := context.Background(), dbtest.New(t), clock.NewFake(start)
	q := store.New(db)
	s := &Service{DB: db, Clock: clk, Log: slog.New(slog.NewTextHandler(io.Discard, nil)), PayTo: "017", Price: 20000}
	a, b := bookingtest.NewProvider(t, db).Provider, bookingtest.NewProvider(t, db).Provider

	is := func(err, want error) {
		t.Helper()
		if !errors.Is(err, want) {
			t.Fatalf("got %v, want %v", err, want)
		}
	}
	is(s.Submit(ctx, a.ID, 2, "9BC4XK72LM"), ErrMonths)
	is(s.Submit(ctx, a.ID, 1, "abc"), ErrReference)
	is(s.Submit(ctx, a.ID, 3, " 9bc4 xk72lm "), nil)
	is(s.Submit(ctx, a.ID, 3, "9BC4XK72LM"), nil) // double tap
	is(s.Submit(ctx, a.ID, 1, "OTHER12345"), ErrPending)
	is(s.Submit(ctx, b.ID, 1, "9BC4XK72LM"), ErrUsed)

	pays, err := q.ListSubscriptionPayments(ctx, a.ID)
	if err != nil || len(pays) != 1 || pays[0].AmountMinor != 60000 || pays[0].Reference != "9BC4XK72LM" {
		t.Fatalf("got %+v, %v", pays, err)
	}

	// Two operators at once: it counts once.
	var wg sync.WaitGroup
	errs := make([]error, 8)
	for i := range errs {
		wg.Go(func() { _, errs[i] = s.Confirm(ctx, pays[0].ID) })
	}
	wg.Wait()
	good := 0
	for _, err := range errs {
		if err == nil {
			good++
		} else {
			is(err, ErrDecided)
		}
	}
	p, _ := q.GetProvider(ctx, a.ID)
	if want := start.AddDate(0, 3, 0); good != 1 || p.Plan != Paid || !p.OpenUntil.Equal(want) {
		t.Fatalf("%d confirmed, plan %s until %v, want %v", good, p.Plan, p.OpenUntil, want)
	}
	_, err = s.Reject(ctx, pays[0].ID)
	is(err, ErrDecided)
	_, err = s.Confirm(ctx, 999)
	is(err, ErrDecided)
	is(s.Submit(ctx, a.ID, 1, "9BC4XK72LM"), ErrUsed) // the same money twice

	// A refused one changes nothing and may be sent again.
	is(s.Submit(ctx, b.ID, 1, "TYPO123456"), nil)
	pays, _ = q.ListSubscriptionPayments(ctx, b.ID)
	_, err = s.Reject(ctx, pays[0].ID)
	is(err, nil)
	if p, _ = q.GetProvider(ctx, b.ID); p.Plan != None || p.OpenUntil != nil {
		t.Errorf("a refused payment changed the plan: %+v", p)
	}
	is(s.Submit(ctx, b.ID, 1, "TYPO123456"), nil)

	var audits int
	if err := db.QueryRow(ctx, `SELECT count(*) FROM audit_log WHERE action LIKE 'subscription.%'`).Scan(&audits); err != nil || audits != 5 {
		t.Errorf("%d audit entries, want 5 (%v)", audits, err)
	}
}
