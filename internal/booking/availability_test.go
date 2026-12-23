package booking_test

import (
	"slices"
	"testing"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/store"
)

func slotIDs(times []booking.OpenTime) []int64 {
	ids := []int64{}
	for _, t := range times {
		ids = append(ids, t.SlotID)
	}
	return ids
}

func wantIDs(t *testing.T, got []booking.OpenTime, want ...store.Slot) {
	t.Helper()
	ids := []int64{}
	for _, s := range want {
		ids = append(ids, s.ID)
	}
	if !slices.Equal(slotIDs(got), ids) {
		t.Fatalf("got slots %v, want %v", slotIDs(got), ids)
	}
}

func (e *env) openTimes(svc store.Service) []booking.OpenTime {
	e.t.Helper()
	got, err := e.eng.OpenTimes(e.ctx, svc)
	if err != nil {
		e.t.Fatal(err)
	}
	return got
}

func TestOpenTimesWindowAndOverlaps(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	beard := e.p.Service(t, bookingtest.Appointment("Beard trim", 15*time.Minute))

	e.p.Slot(t, cut, now0.Add(119*time.Minute)) // inside min notice
	first := e.p.Slot(t, cut, now0.Add(120*time.Minute))
	ten := e.p.Slot(t, cut, slotTime(0, 0))
	eleven := e.p.Slot(t, cut, slotTime(1, 0))
	last := e.p.Slot(t, cut, now0.Add(60*24*time.Hour))
	e.p.Slot(t, cut, now0.Add(60*24*time.Hour+time.Minute)) // beyond max advance
	wantIDs(t, e.openTimes(cut), first, ten, eleven, last)

	// A beard trim at 10:15 takes the barber's time from the 10:00 haircut.
	e.mustBook(e.p.Slot(t, beard, slotTime(0, 15)), 1)
	wantIDs(t, e.openTimes(cut), first, eleven, last)

	// Time off hides times too.
	if err := e.eng.AddTimeOff(e.ctx, booking.TimeOffInput{ProviderID: e.p.Provider.ID, ResourceIDs: []int64{e.p.Resource.ID}, Start: slotTime(1, 0), End: slotTime(2, 0), Note: "", Actor: booking.Provider}); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, e.openTimes(cut), first, last)
}

func TestOpenTimesSpots(t *testing.T) {
	e := newEnv(t)
	p := bookingtest.Ticket("Yoga", time.Hour)
	p.Capacity, p.MaxPerBooking = 5, 5
	svc := e.p.Service(t, p)
	a, b := e.p.Slot(t, svc, slotTime(0, 0)), e.p.Slot(t, svc, slotTime(2, 0))
	e.mustBook(a, 5)
	e.mustBook(b, 2)

	got := e.openTimes(svc)
	wantIDs(t, got, a, b)
	if got[0].Left != 0 || got[1].Left != 3 {
		t.Errorf("left = %d, %d; want 0, 3", got[0].Left, got[1].Left)
	}
	wantIDs(t, booking.Nearest(got, a.StartTime, 3, 4), b)
	wantIDs(t, booking.Nearest(got, a.StartTime, 4, 4))
}

func TestNearestPicksClosestInOrder(t *testing.T) {
	var times []booking.OpenTime
	for i := range 6 {
		times = append(times, booking.OpenTime{SlotID: int64(i), Start: slotTime(i, 0), Left: 1})
	}
	got := slotIDs(booking.Nearest(times, slotTime(3, 10), 1, 3))
	if !slices.Equal(got, []int64{2, 3, 4}) {
		t.Errorf("got %v", got)
	}
}

func TestMoveTimes(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	ten := e.p.Slot(t, svc, slotTime(0, 0))
	quarter := e.p.Slot(t, svc, slotTime(0, 15))
	noon := e.p.Slot(t, svc, slotTime(2, 0))
	b := e.mustBook(ten, 1)

	// Others can't have 10:15, but this booking can move there.
	wantIDs(t, booking.Nearest(e.openTimes(svc), ten.StartTime, 1, 9), noon)
	got, err := e.eng.MoveTimes(e.ctx, svc, b)
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, got, quarter, noon)

	// Every offered time really works.
	if _, err := e.eng.Reschedule(e.ctx, booking.RescheduleInput{
		ProviderID: b.ProviderID, BookingID: b.ID, NewSlotID: quarter.ID, Actor: booking.Customer,
	}); err != nil {
		t.Fatal(err)
	}

	// Time off is never looked past.
	b, _ = e.eng.Get(e.ctx, b.ProviderID, b.ID)
	if err := e.eng.AddTimeOff(e.ctx, booking.TimeOffInput{ProviderID: e.p.Provider.ID, ResourceIDs: []int64{e.p.Resource.ID}, Start: slotTime(2, 0), End: slotTime(3, 0), Note: "", Actor: booking.Provider}); err != nil {
		t.Fatal(err)
	}
	if got, err = e.eng.MoveTimes(e.ctx, svc, b); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, got, ten)
}

func TestManageTokenRecovery(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	c, err := e.book(e.p.Slot(t, svc, slotTime(0, 0)), 1)
	if err != nil {
		t.Fatal(err)
	}
	pid, id := e.p.Provider.ID, c.Booking.ID

	got, err := e.eng.ManageToken(e.ctx, pid, id)
	if err != nil || got != c.ManageToken {
		t.Fatalf("same key: %q, %v; want the original token", got, err)
	}
	other := bookingtest.NewProvider(t, e.db)
	_, err = e.eng.ManageToken(e.ctx, other.Provider.ID, id)
	wantErr(t, err, booking.ErrNotFound)

	// After the server key changes, the booking gets one new working link.
	eng2, err := booking.New(booking.Config{DB: e.db, Clock: e.clk, TokenKey: []byte("another-token-key-0123456789abcdefghijk")})
	if err != nil {
		t.Fatal(err)
	}
	if b, err := eng2.FindByManageToken(e.ctx, c.ManageToken); err != nil || b.ID != id {
		t.Fatalf("old link must keep working: %v", err)
	}
	fresh, err := eng2.ManageToken(e.ctx, pid, id)
	if err != nil || fresh == c.ManageToken {
		t.Fatalf("new key: %q, %v", fresh, err)
	}
	if b, err := eng2.FindByManageToken(e.ctx, fresh); err != nil || b.ID != id {
		t.Fatalf("new link: %v", err)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'booking.new_link' AND entity_id = $1`, id); n != 1 {
		t.Errorf("audit entries = %d", n)
	}
}

func TestCustomerUpdates(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	b := e.mustBook(e.p.Slot(t, svc, slotTime(0, 0)), 1)
	if got, err := e.eng.CustomerUpdates(e.ctx, b.ProviderID, b.ID); err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: b.ProviderID, BookingID: b.ID, Actor: booking.Provider, Reason: "Sick today"}); err != nil {
		t.Fatal(err)
	}
	got, err := e.eng.CustomerUpdates(e.ctx, b.ProviderID, b.ID)
	if err != nil || len(got) != 1 || got[0].Kind != "cancelled" || got[0].Message != "Sick today" {
		t.Fatalf("got %+v, %v", got, err)
	}
	other := bookingtest.NewProvider(t, e.db)
	if got, _ := e.eng.CustomerUpdates(e.ctx, other.Provider.ID, b.ID); len(got) != 0 {
		t.Errorf("another provider sees %v", got)
	}
}
