package business

import (
	"errors"
	"testing"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

// Three real grounds that were set up twice, for football and for cricket.
func TestJoinPlaces(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.Create(e.ctx, e.account("a@example.com").ID, Input{Name: "Goal Box", Phone: "01711-000001", Zone: "Asia/Dhaka", Type: "turf"})
	if err != nil {
		t.Fatal(err)
	}
	game := func(name string) (store.Service, []store.Resource) {
		svc := e.save(p, 0, func(in *ServiceInput) { in.Name, in.Minutes, in.NewPlaces, in.People = name, 60, 3, nil }, false)
		e.hours(p, HoursInput{ServiceID: svc.ID, Hours: []Hours{day(2, 10, 12)}})
		who, err := e.q.ListServiceResources(e.ctx, store.ListServiceResourcesParams{ProviderID: p.ID, ServiceID: svc.ID})
		if err != nil {
			t.Fatal(err)
		}
		return svc, who
	}
	football, f := game("Football")
	cricket, c := game("Cricket")
	eng, err := booking.New(booking.Config{DB: e.db, Clock: e.svc.clock, TokenKey: bookingtest.TokenKey})
	if err != nil {
		t.Fatal(err)
	}
	book := func(svc store.Service, r store.Resource, nth int, key string) {
		t.Helper()
		var id int64
		if err := e.db.QueryRow(e.ctx, `SELECT id FROM slots WHERE service_id = $1 AND resource_id = $2 AND status = 'open' ORDER BY start_time OFFSET $3 LIMIT 1`, svc.ID, r.ID, nth).Scan(&id); err != nil {
			t.Fatal(err)
		}
		if _, err := eng.Create(e.ctx, booking.CreateInput{ProviderID: p.ID, SlotID: id, Quantity: 1, Via: booking.ViaProvider,
			Customer: booking.CustomerInput{Name: "Rahim", Phone: "+8801711111111"}, IdempotencyKey: "a-long-enough-key-" + key}); err != nil {
			t.Fatal(err)
		}
	}
	book(football, f[0], 0, "1")
	book(cricket, c[0], 0, "2") // the same real ground at the same time
	book(cricket, c[1], 1, "3")

	// A ground can't be joined with one that goes away itself, or with itself.
	err = e.svc.JoinPlaces(e.ctx, p.ID, map[int64]int64{c[0].ID: f[0].ID, f[0].ID: c[1].ID})
	wantInvalid(t, err, "join")
	wantInvalid(t, e.svc.JoinPlaces(e.ctx, p.ID, nil), "join")
	if err := e.svc.JoinPlaces(e.ctx, p.ID, map[int64]int64{c[0].ID: c[0].ID}); !errors.Is(err, ErrNotFound) {
		t.Errorf("with itself: %v", err)
	}

	same := map[int64]int64{}
	for i := range c {
		same[c[i].ID] = f[i].ID
	}
	if err := e.svc.JoinPlaces(e.ctx, p.ID, same); err != nil {
		t.Fatal(err)
	}
	for _, svc := range []store.Service{football, cricket} {
		if got := e.names(p, svc); got != "Ground 1, Ground 2, Ground 3" {
			t.Errorf("%s: %s", svc.Name, got)
		}
	}
	moved, left := 0, 0
	for i := range c {
		n, stay, err := eng.MoveUpcoming(e.ctx, p.ID, c[i].ID, f[i].ID, booking.Provider)
		if err != nil {
			t.Fatal(err)
		}
		moved, left = moved+n, left+len(stay)
	}
	if moved != 1 || left != 1 {
		t.Errorf("%d moved, %d left, want 1 and 1", moved, left)
	}
	// The one that clashes is shown to the owner.
	if ids, err := e.svc.Conflicts(e.ctx, p.ID); err != nil || len(ids) != 1 {
		t.Errorf("conflicts: %v, %v", ids, err)
	}
	bookingtest.AssertInvariants(t, e.db)
}

func TestSetDayHours(t *testing.T) {
	e := newEnv(t)
	p, err := e.svc.Create(e.ctx, e.account("a@example.com").ID, Input{Name: "Karim", Phone: "01711-000001", Zone: "Asia/Dhaka", Type: "barber"})
	if err != nil {
		t.Fatal(err)
	}
	svc := e.save(p, 0, func(in *ServiceInput) { in.Name, in.Minutes = "Haircut", 60 }, false)
	date := schedule.DateOf(e.svc.clock.Now().AddDate(0, 0, 3))
	in := DayHoursInput{ServiceID: svc.ID, Day: date, Start: 10 * 60, End: 12 * 60}
	if err := e.svc.SetDayHours(e.ctx, p.ID, in, booking.Provider); err != nil {
		t.Fatal(err)
	}
	if n := e.open(svc, 0); n != 2 {
		t.Errorf("%d times", n)
	}
	for name, change := range map[string]func(*DayHoursInput){
		"backwards": func(in *DayHoursInput) { in.Start, in.End = in.End, in.Start },
		"nothing":   func(in *DayHoursInput) { in.Start = -1 },
		"too short": func(in *DayHoursInput) { in.End = in.Start + 30 },
		"over":      func(in *DayHoursInput) { in.Day = date.AddDays(-10) },
		"far":       func(in *DayHoursInput) { in.Day = date.AddDays(500) },
	} {
		bad := in
		change(&bad)
		if err := e.svc.SetDayHours(e.ctx, p.ID, bad, booking.Provider); err == nil {
			t.Errorf("%s: no error", name)
		} else {
			wantInvalid(t, err, "day")
		}
	}
	in.ServiceID += 1000
	if err := e.svc.SetDayHours(e.ctx, p.ID, in, booking.Provider); !errors.Is(err, ErrNotFound) {
		t.Errorf("unknown service: %v", err)
	}
}
