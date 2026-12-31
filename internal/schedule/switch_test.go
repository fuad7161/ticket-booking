package schedule_test

import (
	"errors"
	"sync"
	"testing"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

// turf is football and cricket on the same three grounds, 18:00 to 21:00.
func (e *env) turf() (football, cricket store.Service, grounds []store.Resource) {
	e.t.Helper()
	grounds = []store.Resource{e.p.Resource, e.p.Person(e.t, "Ground 2"), e.p.Person(e.t, "Ground 3")}
	make := func(name string) store.Service {
		p := bookingtest.Appointment(name, time.Hour)
		p.MaxAdvanceDays = 7
		svc := e.p.Service(e.t, p)
		e.p.Link(e.t, svc, grounds...)
		for wd := range time.Weekday(7) {
			e.rule(svc, wd, 18*60, 21*60)
		}
		e.sync(svc)
		return svc
	}
	return make("Football"), make("Cricket"), grounds
}

func march(day int) schedule.Date { return schedule.Date{Year: 2026, Month: time.March, Day: day} }

func (e *env) turn(on bool, svc, who int64, day schedule.Date, minute int) {
	e.t.Helper()
	if err := e.gen.SwitchDay(e.ctx, e.p.Provider.ID, schedule.Switch{ServiceID: svc, ResourceID: who, Day: day, Minute: minute, On: on}, booking.Provider); err != nil {
		e.t.Fatalf("switch: %v", err)
	}
}

// open counts the times customers see for a service on a day.
func (e *env) open(svc store.Service, day int) int {
	e.t.Helper()
	times, err := e.eng.ProviderTimes(e.ctx, svc, dhaka(3, day, 0, 0), dhaka(3, day+1, 0, 0), nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return len(times)
}

func (e *env) want(what string, svc store.Service, day, n int) {
	e.t.Helper()
	if got := e.open(svc, day); got != n {
		e.t.Errorf("%s: %s on %d March has %d free times, want %d", what, svc.Name, day, got, n)
	}
}

func TestSwitchDay(t *testing.T) {
	e := newEnv(t)
	football, cricket, g := e.turf()
	all := schedule.WholeDay
	e.want("before", football, 4, 9)

	// Two cricket grounds and one football ground off, on one day only.
	e.turn(false, cricket.ID, g[0].ID, march(4), all)
	e.turn(false, cricket.ID, g[1].ID, march(4), all)
	e.turn(false, football.ID, g[2].ID, march(4), all)
	e.want("grounds off", football, 4, 6)
	e.want("grounds off", cricket, 4, 3)
	e.want("another day", cricket, 5, 9)

	// The daily run leaves it that way.
	if res := e.sync(cricket); res.Created+res.Reopened+res.Updated+res.Closed != 0 {
		t.Errorf("sync after switching: %+v", res)
	}

	// One ground off for every game, then a whole game, then everything.
	e.turn(true, 0, 0, march(4), all)
	e.want("all on again", football, 4, 9)
	e.want("all on again", cricket, 4, 9)
	e.turn(false, 0, g[0].ID, march(4), all)
	e.want("ground closed", football, 4, 6)
	e.want("ground closed", cricket, 4, 6)
	e.turn(false, cricket.ID, 0, march(4), all)
	e.want("no cricket", cricket, 4, 0)
	e.turn(false, 0, 0, march(4), all)
	e.want("day closed", football, 4, 0)

	// From nothing on to one time on.
	e.turn(true, cricket.ID, g[1].ID, march(4), 19*60)
	e.want("only 7 PM", cricket, 4, 1)
	e.want("only 7 PM", football, 4, 0)
	e.turn(false, cricket.ID, g[1].ID, march(4), 19*60)
	e.want("off again", cricket, 4, 0)
	e.turn(true, 0, 0, march(4), all)
	e.want("on", cricket, 4, 9)
	e.turn(false, cricket.ID, g[1].ID, march(4), 18*60)
	e.want("one time off", cricket, 4, 8)
	e.turn(true, cricket.ID, g[1].ID, march(4), 18*60)
	e.want("one time on", cricket, 4, 9)

	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'day.switch'`); n != 12 {
		t.Errorf("%d audit entries", n)
	}
	for name, in := range map[string]schedule.Switch{
		"yesterday":     {Day: march(1), Minute: all},
		"in two years":  {Day: schedule.Date{Year: 2028, Month: 1, Day: 1}, Minute: all},
		"other service": {ServiceID: football.ID + 1000, Day: march(4), Minute: all},
		"time for all":  {ServiceID: football.ID, Day: march(4), Minute: 18 * 60},
	} {
		if err := e.gen.SwitchDay(e.ctx, e.p.Provider.ID, in, booking.Provider); !errors.Is(err, schedule.ErrInPast) && !errors.Is(err, schedule.ErrTooFar) && !errors.Is(err, schedule.ErrNotFound) {
			t.Errorf("%s: %v", name, err)
		}
	}
	other := bookingtest.NewProvider(t, e.db)
	if err := e.gen.SwitchDay(e.ctx, other.Provider.ID, schedule.Switch{ServiceID: football.ID, Day: march(4), Minute: all}, booking.Provider); !errors.Is(err, schedule.ErrNotFound) {
		t.Errorf("another business: %v", err)
	}
}

// Switching off keeps bookings, is no conflict, and a cancelled booking's time
// doesn't come back.
func TestSwitchDayKeepsBookings(t *testing.T) {
	e := newEnv(t)
	football, cricket, g := e.turf()
	slot := e.slotAt(football, dhaka(3, 4, 18, 0)) // the first ground
	made, err := e.book(slot)
	if err != nil {
		t.Fatal(err)
	}
	e.want("ground booked for football", cricket, 4, 8)
	e.turn(false, football.ID, 0, march(4), schedule.WholeDay)
	if got := e.p.GetSlot(t, slot.ID); got.BookedCount != 1 || got.Status != "closed" {
		t.Errorf("booked time: %+v", got)
	}
	if ids, err := e.gen.Conflicts(e.ctx, e.p.Provider.ID); err != nil || len(ids) != 0 {
		t.Errorf("conflicts: %v, %v", ids, err)
	}
	if res := e.sync(football); len(res.Conflicts) != 0 {
		t.Errorf("sync: %+v", res)
	}
	if _, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: e.p.Provider.ID, BookingID: made.Booking.ID, Actor: booking.Provider}); err != nil {
		t.Fatal(err)
	}
	e.want("after cancelling", football, 4, 0)
	e.want("after cancelling", cricket, 4, 9)
	e.turn(true, football.ID, g[0].ID, march(4), schedule.WholeDay)
	e.want("on again", football, 4, 3)
}

// A class with some people in it stops taking more, and starts again.
func TestSwitchDayClass(t *testing.T) {
	e := newEnv(t)
	p := bookingtest.Ticket("Yoga", time.Hour)
	p.MaxAdvanceDays = 7
	yoga := e.p.Service(t, p)
	e.rule(yoga, time.Wednesday, 7*60, 8*60)
	e.sync(yoga)
	extra, err := e.gen.AddSlot(e.ctx, e.p.Provider.ID, yoga.ID, e.p.Resource.ID, dhaka(3, 4, 17, 0), booking.Provider)
	if err != nil {
		t.Fatal(err)
	}
	class := e.slotAt(yoga, dhaka(3, 4, 7, 0))
	if _, err := e.book(class); err != nil {
		t.Fatal(err)
	}
	e.want("before", yoga, 4, 2)
	e.turn(false, yoga.ID, 0, march(4), schedule.WholeDay)
	e.want("off", yoga, 4, 0)
	if e.p.HasBlock(t, extra.ID) || !e.p.HasBlock(t, class.ID) {
		t.Error("an empty class still holds its time, or a booked one lost it")
	}
	if _, err := e.gen.AddSlot(e.ctx, e.p.Provider.ID, yoga.ID, e.p.Resource.ID, dhaka(3, 4, 20, 0), booking.Provider); !errors.Is(err, schedule.ErrSwitchedOff) {
		t.Errorf("one more session on a day that is off: %v", err)
	}
	e.sync(yoga)
	e.turn(true, yoga.ID, 0, march(4), schedule.WholeDay)
	e.want("on", yoga, 4, 2)
	if !e.p.HasBlock(t, extra.ID) {
		t.Error("the one-time session doesn't hold its time again")
	}
}

// A cancelled day stays closed when the daily run comes by, also a class
// where someone has already checked in.
func TestCancelledDayStaysClosed(t *testing.T) {
	e := newEnv(t)
	p := bookingtest.Ticket("Yoga", time.Hour)
	p.MaxAdvanceDays = 7
	yoga := e.p.Service(t, p)
	e.rule(yoga, time.Monday, 14*60, 15*60)
	e.sync(yoga)
	slot := e.slotAt(yoga, dhaka(3, 2, 14, 0)) // in four hours
	made, err := e.book(slot)
	if err != nil {
		t.Fatal(err)
	}
	e.clk.Advance(3*time.Hour + 30*time.Minute)
	if _, err := e.eng.MarkAttended(e.ctx, e.p.Provider.ID, made.Booking.ID, booking.Provider); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(e.ctx, `UPDATE slots SET status = 'closed' WHERE id = $1`, slot.ID); err != nil { // as CancelDay does
		t.Fatal(err)
	}
	e.sync(yoga)
	if got := e.p.GetSlot(t, slot.ID); got.Status != "closed" {
		t.Errorf("the daily run opened it: %+v", got)
	}
	e.db.Exec(e.ctx, `UPDATE slots SET status = 'open' WHERE id = $1`, slot.ID) // for the check at the end
}

func TestDayHoursAndCopy(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(12) // closed on Fridays
	e.sync(svc)
	set := func(day int, w *schedule.Window) {
		t.Helper()
		if err := e.gen.SetDayHours(e.ctx, e.p.Provider.ID, []int64{svc.ID}, march(day), w, booking.Provider); err != nil {
			t.Fatal(err)
		}
	}
	e.want("Friday", svc, 6, 0)
	set(6, &schedule.Window{Start: 15 * 60, End: 17 * 60})
	e.want("open this Friday", svc, 6, 4)
	e.want("next Friday", svc, 13, 0)
	e.sync(svc)
	e.want("after the daily run", svc, 6, 4)

	e.turn(false, svc.ID, e.p.Resource.ID, march(6), 15*60)
	e.want("one time off", svc, 6, 3)
	if err := e.gen.CopyDay(e.ctx, e.p.Provider.ID, march(6), []schedule.Date{march(6), march(7), march(13)}, booking.Provider); err != nil {
		t.Fatal(err)
	}
	e.want("copied", svc, 13, 3)
	e.want("copied", svc, 7, 3)
	e.want("in between", svc, 8, 4)
	set(6, nil)
	e.want("weekly again", svc, 6, 0)

	// Copying a plain day clears the switches and hours of the other.
	if err := e.gen.CopyDay(e.ctx, e.p.Provider.ID, march(8), []schedule.Date{march(7)}, booking.Provider); err != nil {
		t.Fatal(err)
	}
	e.want("plain again", svc, 7, 4)
}

// A date after the booking window can be planned; it counts once it opens.
func TestSwitchFarAhead(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(3)
	e.sync(svc)
	e.turn(false, 0, 0, march(16), schedule.WholeDay)
	if n := e.count(`SELECT count(*) FROM slots WHERE start_time > $1`, dhaka(3, 7, 0, 0)); n != 0 {
		t.Errorf("%d times after the window", n)
	}
	e.clk.Advance(12 * 24 * time.Hour)
	e.sync(svc)
	e.want("off", svc, 16, 0)
	e.want("on", svc, 17, 4)
}

// A shorter window leaves later bookings alone: no conflict, no cancelling.
func TestShorterWindow(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(12)
	e.sync(svc)
	if _, err := e.book(e.slotAt(svc, dhaka(3, 12, 10, 0))); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(e.ctx, `UPDATE services SET max_advance_days = 3 WHERE id = $1`, svc.ID); err != nil {
		t.Fatal(err)
	}
	if res := e.sync(svc); len(res.Conflicts) != 0 || res.Closed == 0 {
		t.Errorf("sync: %+v", res)
	}
	if ids, err := e.gen.Conflicts(e.ctx, e.p.Provider.ID); err != nil || len(ids) != 0 {
		t.Errorf("conflicts: %v, %v", ids, err)
	}
}

// Switching while customers book: every booking lands on a time that was on,
// and afterwards nothing is free.
func TestSwitchDayWhileBooking(t *testing.T) {
	e := newEnv(t)
	football, cricket, _ := e.turf()
	var wg sync.WaitGroup
	for h := 18; h < 21; h++ {
		for _, svc := range []store.Service{football, cricket} {
			slot := e.slotAt(svc, dhaka(3, 4, h, 0))
			wg.Go(func() {
				if _, err := e.eng.Create(e.ctx, booking.CreateInput{
					ProviderID: e.p.Provider.ID, SlotID: slot.ID, Quantity: 1, Via: booking.ViaProvider, AnyResource: true,
					Customer:       booking.CustomerInput{Name: "Rahim", Phone: "+8801711111111"},
					IdempotencyKey: "key-" + svc.Name + slot.StartTime.Format("20060102T1504"),
				}); err != nil && !errors.Is(err, booking.ErrSlotUnavailable) && !errors.Is(err, booking.ErrTimeTaken) {
					t.Errorf("booking: %v", err)
				}
			})
		}
	}
	for range 3 {
		wg.Go(func() {
			if err := e.gen.SwitchDay(e.ctx, e.p.Provider.ID, schedule.Switch{Day: march(4), Minute: schedule.WholeDay}, booking.Provider); err != nil {
				t.Errorf("switch: %v", err)
			}
		})
	}
	wg.Wait()
	e.want("off", football, 4, 0)
	e.want("off", cricket, 4, 0)
}
