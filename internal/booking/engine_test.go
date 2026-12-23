package booking_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/store"
)

var (
	now0 = time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC) // Mon 10:00 in Dhaka
	base = now0.Add(48 * time.Hour)                    // a slot start: inside the window, before the 24h cut-off
)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *pgxpool.Pool
	clk *clock.Fake
	eng *booking.Engine
	p   bookingtest.Provider
}

// newEnv gives each test its own schema, engine and provider, and checks
// the invariants when the test ends.
func newEnv(t *testing.T) *env {
	t.Helper()
	t.Parallel()
	db := dbtest.New(t)
	clk := clock.NewFake(now0)
	eng, err := booking.New(booking.Config{DB: db, Clock: clk, TokenKey: bookingtest.TokenKey})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, ctx: context.Background(), db: db, clk: clk, eng: eng, p: bookingtest.NewProvider(t, db)}
	t.Cleanup(func() { bookingtest.AssertInvariants(t, db) })
	return e
}

var seq atomic.Int64

func newKey() string   { return fmt.Sprintf("idem-%016d", seq.Add(1)) }
func newPhone() string { return fmt.Sprintf("+88017%08d", seq.Add(1)) }
func slotTime(h, m int) time.Time {
	return base.Add(time.Duration(h)*time.Hour + time.Duration(m)*time.Minute)
}

func (e *env) input(slot store.Slot, qty int, via booking.Via) booking.CreateInput {
	return booking.CreateInput{
		ProviderID:     e.p.Provider.ID,
		SlotID:         slot.ID,
		Customer:       booking.CustomerInput{Name: "Rahim", Phone: newPhone()},
		Quantity:       qty,
		IdempotencyKey: newKey(),
		Via:            via,
	}
}

func (e *env) book(slot store.Slot, qty int) (booking.Created, error) {
	return e.eng.Create(e.ctx, e.input(slot, qty, booking.ViaOnline))
}

func (e *env) mustBook(slot store.Slot, qty int) booking.Booking {
	e.t.Helper()
	c, err := e.book(slot, qty)
	if err != nil {
		e.t.Fatalf("book slot %d: %v", slot.ID, err)
	}
	return c.Booking
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	return bookingtest.Count(e.t, e.db, sql, args...)
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got error %v, want %v", got, want)
	}
}

// ---------------------------------------------------------------- Create

func TestCreate(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	slot := e.p.Slot(t, svc, slotTime(0, 0))

	in := e.input(slot, 1, booking.ViaOnline)
	c, err := e.eng.Create(e.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	b := c.Booking
	if c.Replayed || b.Status != booking.StatusConfirmed || b.Quantity != 1 || b.SlotID != slot.ID {
		t.Errorf("unexpected booking %+v", b)
	}
	if b.ServiceName != "Haircut" || b.PriceMinor == nil || *b.PriceMinor != 30000 || b.Currency != "BDT" {
		t.Errorf("snapshots: name=%q price=%v currency=%q", b.ServiceName, b.PriceMinor, b.Currency)
	}
	if !regexp.MustCompile(`^[2-9A-HJ-NP-Z]{8}$`).MatchString(b.Code) {
		t.Errorf("code %q", b.Code)
	}
	if !b.Start.Equal(slot.StartTime) || b.CustomerPhone != in.Customer.Phone || b.Via != booking.ViaOnline {
		t.Errorf("detail %+v", b)
	}
	if s := e.p.GetSlot(t, slot.ID); s.BookedCount != 1 || !e.p.HasBlock(t, slot.ID) {
		t.Errorf("slot booked_count=%d, has block=%v", s.BookedCount, e.p.HasBlock(t, slot.ID))
	}

	// The manage link finds the booking; only the token's hash is stored.
	found, err := e.eng.FindByManageToken(e.ctx, c.ManageToken)
	if err != nil || found.ID != b.ID {
		t.Errorf("FindByManageToken: %v, %d", err, found.ID)
	}
	if n := e.count(`SELECT count(*) FROM bookings WHERE manage_token_hash = convert_to($1, 'UTF8')`, c.ManageToken); n != 0 {
		t.Error("manage token stored in plain text")
	}
	if _, err := e.eng.FindByManageToken(e.ctx, "not-a-token"); !errors.Is(err, booking.ErrNotFound) {
		t.Errorf("unknown token: %v", err)
	}
	if found, err := e.eng.FindByCode(e.ctx, e.p.Provider.ID, b.Code); err != nil || found.ID != b.ID {
		t.Errorf("FindByCode: %v", err)
	}

	// Side effects in the same transaction.
	if n := e.count(`SELECT count(*) FROM notifications WHERE booking_id = $1 AND recipient = 'provider' AND kind = 'new_booking'`, b.ID); n != 1 {
		t.Errorf("provider notifications = %d", n)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE entity = 'booking' AND entity_id = $1 AND action = 'booking.create' AND actor_kind = 'customer'`, b.ID); n != 1 {
		t.Errorf("audit entries = %d", n)
	}
}

func TestCreateIsIdempotent(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	slot := e.p.Slot(t, svc, slotTime(0, 0))

	in := e.input(slot, 2, booking.ViaOnline)
	first, err := e.eng.Create(e.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	again, err := e.eng.Create(e.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	if !again.Replayed || again.Booking.ID != first.Booking.ID || again.ManageToken != first.ManageToken {
		t.Errorf("retry: replayed=%v id=%d/%d same token=%v", again.Replayed, again.Booking.ID, first.Booking.ID, again.ManageToken == first.ManageToken)
	}
	if s := e.p.GetSlot(t, slot.ID); s.BookedCount != 2 {
		t.Errorf("booked_count = %d, want 2", s.BookedCount)
	}
	// The key is per provider: another provider may use the same one.
	other := bookingtest.NewProvider(t, e.db)
	oslot := other.Slot(t, other.Service(t, bookingtest.Ticket("Yoga", time.Hour)), slotTime(0, 0))
	in.ProviderID, in.SlotID = other.Provider.ID, oslot.ID
	c, err := e.eng.Create(e.ctx, in)
	if err != nil || c.Replayed || c.ManageToken == first.ManageToken {
		t.Errorf("other provider, same key: err=%v replayed=%v", err, c.Replayed)
	}
}

func TestCreateRules(t *testing.T) {
	e := newEnv(t)
	appt := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	ticket := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))

	t.Run("closed slot", func(t *testing.T) {
		s := e.p.Slot(t, appt, slotTime(1, 0))
		if _, err := e.db.Exec(e.ctx, `UPDATE slots SET status = 'closed' WHERE id = $1`, s.ID); err != nil {
			t.Fatal(err)
		}
		_, err := e.book(s, 1)
		wantErr(t, err, booking.ErrSlotUnavailable)
	})
	t.Run("archived service", func(t *testing.T) {
		svc := e.p.Service(t, bookingtest.Appointment("Old", 30*time.Minute))
		s := e.p.Slot(t, svc, slotTime(2, 0))
		if _, err := e.db.Exec(e.ctx, `UPDATE services SET archived_at = now() WHERE id = $1`, svc.ID); err != nil {
			t.Fatal(err)
		}
		_, err := e.book(s, 1)
		wantErr(t, err, booking.ErrSlotUnavailable)
	})
	t.Run("archived provider", func(t *testing.T) {
		gone := bookingtest.NewProvider(t, e.db)
		s := gone.Slot(t, gone.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute)), slotTime(2, 0))
		if _, err := e.db.Exec(e.ctx, `UPDATE providers SET archived_at = now() WHERE id = $1`, gone.Provider.ID); err != nil {
			t.Fatal(err)
		}
		in := e.input(s, 1, booking.ViaOnline)
		in.ProviderID = gone.Provider.ID
		_, err := e.eng.Create(e.ctx, in)
		wantErr(t, err, booking.ErrSlotUnavailable)
	})
	t.Run("inside min notice", func(t *testing.T) {
		s := e.p.Slot(t, appt, now0.Add(time.Hour))
		_, err := e.book(s, 1)
		wantErr(t, err, booking.ErrTooLate)
	})
	t.Run("beyond max advance", func(t *testing.T) {
		s := e.p.Slot(t, appt, now0.Add(61*24*time.Hour))
		_, err := e.book(s, 1)
		wantErr(t, err, booking.ErrTooEarly)
	})
	t.Run("more than max per booking", func(t *testing.T) {
		s := e.p.Slot(t, ticket, slotTime(3, 0))
		_, err := e.book(s, 6)
		wantErr(t, err, booking.ErrTooMany)
	})
	t.Run("full and too few spots", func(t *testing.T) {
		s := e.p.Slot(t, ticket, slotTime(5, 0))
		for range 3 {
			e.mustBook(s, 5)
		}
		e.mustBook(s, 2) // 17 of 20
		_, err := e.book(s, 4)
		var few *booking.TooFewSpotsError
		if !errors.As(err, &few) || few.Left != 3 || !errors.Is(err, booking.ErrTooFewSpots) {
			t.Fatalf("got %v, want TooFewSpotsError{Left: 3}", err)
		}
		e.mustBook(s, 3)
		_, err = e.book(s, 1)
		wantErr(t, err, booking.ErrSlotFull)
	})
	t.Run("provider skips window and max, never capacity", func(t *testing.T) {
		soon := e.p.Slot(t, ticket, now0.Add(30*time.Minute))
		in := e.input(soon, 8, booking.ViaProvider)
		c, err := e.eng.Create(e.ctx, in)
		if err != nil || c.Booking.Via != booking.ViaProvider {
			t.Fatalf("provider booking: %v", err)
		}
		if n := e.count(`SELECT count(*) FROM notifications WHERE booking_id = $1`, c.Booking.ID); n != 0 {
			t.Errorf("provider's own booking notified them (%d)", n)
		}
		_, err = e.eng.Create(e.ctx, e.input(soon, 13, booking.ViaProvider))
		wantErr(t, err, booking.ErrTooFewSpots)
	})
	t.Run("walk-in during the slot, not after it", func(t *testing.T) {
		running := e.p.Slot(t, appt, now0.Add(-10*time.Minute))
		if _, err := e.eng.Create(e.ctx, e.input(running, 1, booking.ViaProvider)); err != nil {
			t.Fatalf("slot in progress: %v", err)
		}
		ended := e.p.Slot(t, appt, now0.Add(-3*time.Hour))
		_, err := e.eng.Create(e.ctx, e.input(ended, 1, booking.ViaProvider))
		wantErr(t, err, booking.ErrSlotUnavailable)
	})
	t.Run("invalid input", func(t *testing.T) {
		s := e.p.Slot(t, appt, slotTime(7, 0))
		var ie *booking.InputError
		for name, mutate := range map[string]func(*booking.CreateInput){
			"phone":    func(in *booking.CreateInput) { in.Customer.Phone = "01712345678" },
			"name":     func(in *booking.CreateInput) { in.Customer.Name = "   " },
			"quantity": func(in *booking.CreateInput) { in.Quantity = 0 },
			"key":      func(in *booking.CreateInput) { in.IdempotencyKey = "short" },
		} {
			in := e.input(s, 1, booking.ViaOnline)
			mutate(&in)
			if _, err := e.eng.Create(e.ctx, in); !errors.As(err, &ie) {
				t.Errorf("%s: got %v, want InputError", name, err)
			}
		}
	})
	t.Run("same phone is the same customer", func(t *testing.T) {
		s1, s2 := e.p.Slot(t, ticket, slotTime(9, 0)), e.p.Slot(t, ticket, slotTime(11, 0))
		in1, in2 := e.input(s1, 1, booking.ViaOnline), e.input(s2, 1, booking.ViaOnline)
		in2.Customer = booking.CustomerInput{Name: "Rahim Uddin", Phone: in1.Customer.Phone}
		a, err1 := e.eng.Create(e.ctx, in1)
		b, err2 := e.eng.Create(e.ctx, in2)
		if err1 != nil || err2 != nil || a.Booking.CustomerID != b.Booking.CustomerID {
			t.Fatalf("errs %v %v; customers %d %d", err1, err2, a.Booking.CustomerID, b.Booking.CustomerID)
		}
		if got, _ := e.eng.Get(e.ctx, e.p.Provider.ID, a.Booking.ID); got.CustomerName != "Rahim Uddin" {
			t.Errorf("latest name should win, got %q", got.CustomerName)
		}
	})
}

// The "one person can't be in two places" rule (PLAN.md §2).
func TestCreateBlocksOverlappingServices(t *testing.T) {
	e := newEnv(t)
	haircut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	beard := e.p.Service(t, bookingtest.Appointment("Beard trim", 15*time.Minute))

	e.mustBook(e.p.Slot(t, haircut, slotTime(0, 0)), 1) // busy 10:00–10:30

	_, err := e.book(e.p.Slot(t, beard, slotTime(0, 15)), 1)
	wantErr(t, err, booking.ErrTimeTaken)
	_, err = e.book(e.p.Slot(t, haircut, slotTime(0, -15)), 1) // 09:45–10:15
	wantErr(t, err, booking.ErrTimeTaken)
	e.mustBook(e.p.Slot(t, beard, slotTime(0, 30)), 1) // back to back is fine

	t.Run("buffer after", func(t *testing.T) {
		p := bookingtest.Appointment("Color", 60*time.Minute)
		p.BufferAfterMinutes = 15
		color := e.p.Service(t, p)
		e.mustBook(e.p.Slot(t, color, slotTime(3, 0)), 1) // busy 13:00–14:15
		_, err := e.book(e.p.Slot(t, haircut, slotTime(4, 0)), 1)
		wantErr(t, err, booking.ErrTimeTaken)
		e.mustBook(e.p.Slot(t, haircut, slotTime(4, 15)), 1)
	})

	t.Run("time off", func(t *testing.T) {
		if err := e.eng.AddTimeOff(e.ctx, booking.TimeOffInput{ProviderID: e.p.Provider.ID, ResourceIDs: []int64{e.p.Resource.ID}, Start: slotTime(6, 0), End: slotTime(7, 0), Note: "Lunch", Actor: booking.Provider}); err != nil {
			t.Fatal(err)
		}
		_, err := e.book(e.p.Slot(t, haircut, slotTime(6, 30)), 1)
		wantErr(t, err, booking.ErrTimeTaken)
		// Time off over an existing booking is refused.
		err = e.eng.AddTimeOff(e.ctx, booking.TimeOffInput{ProviderID: e.p.Provider.ID, ResourceIDs: []int64{e.p.Resource.ID}, Start: slotTime(0, 0), End: slotTime(1, 0), Note: "Dentist", Actor: booking.Provider})
		wantErr(t, err, booking.ErrTimeTaken)
	})
}

func TestTicketSlotReservesTime(t *testing.T) {
	e := newEnv(t)
	yoga := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	haircut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	class := e.p.Slot(t, yoga, slotTime(0, 0))
	if !e.p.HasBlock(t, class.ID) {
		t.Fatal("a class blocks the calendar as soon as it exists")
	}
	_, err := e.book(e.p.Slot(t, haircut, slotTime(0, 30)), 1)
	wantErr(t, err, booking.ErrTimeTaken)

	b := e.mustBook(class, 2)
	if _, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: e.p.Provider.ID, BookingID: b.ID, Actor: booking.Customer}); err != nil {
		t.Fatal(err)
	}
	if !e.p.HasBlock(t, class.ID) {
		t.Error("an empty class still blocks the calendar")
	}
}

// ---------------------------------------------------------------- Cancel

func TestCancel(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	pid := e.p.Provider.ID

	t.Run("customer before cut-off frees the time", func(t *testing.T) {
		s := e.p.Slot(t, svc, slotTime(0, 0))
		b := e.mustBook(s, 1)
		got, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: b.ID, Actor: booking.Customer, Reason: "can't make it"})
		if err != nil {
			t.Fatal(err)
		}
		if got.Status != booking.StatusCancelled || got.CancelledBy != booking.ActorCustomer || got.CancelledAt == nil {
			t.Errorf("got %+v", got)
		}
		if s := e.p.GetSlot(t, s.ID); s.BookedCount != 0 || e.p.HasBlock(t, s.ID) {
			t.Errorf("slot not freed: booked=%d", s.BookedCount)
		}
		if n := e.count(`SELECT count(*) FROM notifications WHERE booking_id = $1 AND recipient = 'provider' AND kind = 'cancelled'`, b.ID); n != 1 {
			t.Errorf("provider not told (%d)", n)
		}
		// Someone else can now book it.
		e.mustBook(s, 1)

		_, err = e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: b.ID, Actor: booking.Provider})
		wantErr(t, err, booking.ErrInvalidTransition)
	})

	t.Run("customer after cut-off, provider still can", func(t *testing.T) {
		s := e.p.Slot(t, svc, now0.Add(5*time.Hour))
		b := e.mustBook(s, 1)
		_, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: b.ID, Actor: booking.Customer})
		wantErr(t, err, booking.ErrCancelClosed)

		got, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: b.ID, Actor: booking.Provider, Reason: "  Sick today  "})
		if err != nil {
			t.Fatal(err)
		}
		if got.CancelledBy != booking.ActorProvider || got.CancelReason != "Sick today" {
			t.Errorf("got by=%s reason=%q", got.CancelledBy, got.CancelReason)
		}
		var msg string
		if err := e.db.QueryRow(e.ctx, `SELECT message FROM notifications WHERE booking_id = $1 AND recipient = 'customer' AND kind = 'cancelled'`, b.ID).Scan(&msg); err != nil || msg != "Sick today" {
			t.Errorf("customer timeline: %v %q", err, msg)
		}
	})

	t.Run("nobody after start", func(t *testing.T) {
		s := e.p.Slot(t, svc, now0.Add(3*time.Hour))
		b := e.mustBook(s, 1)
		e.clk.Set(now0.Add(3 * time.Hour))
		defer e.clk.Set(now0)
		_, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: b.ID, Actor: booking.Provider})
		wantErr(t, err, booking.ErrAlreadyStarted)
	})
}

// ---------------------------------------------------------------- Reschedule

func TestReschedule(t *testing.T) {
	e := newEnv(t)
	haircut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	beard := e.p.Service(t, bookingtest.Appointment("Beard trim", 15*time.Minute))
	pid := e.p.Provider.ID
	move := func(b booking.Booking, to store.Slot, by booking.Actor) (booking.Booking, error) {
		return e.eng.Reschedule(e.ctx, booking.RescheduleInput{ProviderID: pid, BookingID: b.ID, NewSlotID: to.ID, Actor: by})
	}

	s10, s1015 := e.p.Slot(t, haircut, slotTime(0, 0)), e.p.Slot(t, haircut, slotTime(0, 15))
	b := e.mustBook(s10, 1)

	t.Run("into an overlapping time frees the old one first", func(t *testing.T) {
		got, err := move(b, s1015, booking.Customer)
		if err != nil {
			t.Fatal(err)
		}
		if got.SlotID != s1015.ID || !got.Start.Equal(s1015.StartTime) || got.Code != b.Code {
			t.Errorf("got %+v", got)
		}
		if e.p.GetSlot(t, s10.ID).BookedCount != 0 || e.p.HasBlock(t, s10.ID) || e.p.GetSlot(t, s1015.ID).BookedCount != 1 {
			t.Error("counts or blocks not moved")
		}
		if n := e.count(`SELECT count(*) FROM notifications WHERE booking_id = $1 AND recipient = 'provider' AND kind = 'rescheduled'`, b.ID); n != 1 {
			t.Errorf("provider not told (%d)", n)
		}
		if n := e.count(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'booking.reschedule'`, b.ID); n != 1 {
			t.Errorf("audit entries = %d", n)
		}
		// 10:00 overlaps the new 10:15–10:45 booking now.
		_, err = e.book(s10, 1)
		wantErr(t, err, booking.ErrTimeTaken)
	})

	t.Run("refusals", func(t *testing.T) {
		taken := e.p.Slot(t, haircut, slotTime(2, 0))
		e.mustBook(taken, 1)
		_, err := move(b, taken, booking.Customer)
		wantErr(t, err, booking.ErrSlotFull)

		_, err = move(b, e.p.Slot(t, beard, slotTime(3, 0)), booking.Customer)
		wantErr(t, err, booking.ErrDifferentService)

		_, err = move(b, s1015, booking.Customer)
		wantErr(t, err, booking.ErrSameSlot)

		_, err = move(b, e.p.Slot(t, haircut, now0.Add(time.Hour)), booking.Customer)
		wantErr(t, err, booking.ErrTooLate)
	})

	t.Run("customer after cut-off", func(t *testing.T) {
		late := e.mustBook(e.p.Slot(t, haircut, now0.Add(6*time.Hour)), 1)
		_, err := move(late, e.p.Slot(t, haircut, slotTime(5, 0)), booking.Customer)
		wantErr(t, err, booking.ErrCancelClosed)
		if _, err := move(late, e.p.Slot(t, haircut, slotTime(6, 0)), booking.Provider); err != nil {
			t.Errorf("provider move: %v", err)
		}
	})

	t.Run("cancelled booking", func(t *testing.T) {
		c := e.mustBook(e.p.Slot(t, haircut, slotTime(8, 0)), 1)
		if _, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: c.ID, Actor: booking.Customer}); err != nil {
			t.Fatal(err)
		}
		_, err := move(c, e.p.Slot(t, haircut, slotTime(9, 0)), booking.Customer)
		wantErr(t, err, booking.ErrInvalidTransition)
	})
}

// ---------------------------------------------------------------- Attendance

func TestAttendance(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	pid := e.p.Provider.ID
	s := e.p.Slot(t, svc, slotTime(0, 0))
	b := e.mustBook(s, 3)
	at := func(d time.Duration) { e.clk.Set(s.StartTime.Add(d)) }
	typed := strings.ToLower(b.Code[:4]) + "-" + b.Code[4:] // as typed at the desk: "k7qx-3MWD"

	at(-2 * time.Hour)
	_, err := e.eng.CheckIn(e.ctx, pid, typed, booking.Provider)
	wantErr(t, err, booking.ErrCheckInNotOpen)

	at(-time.Hour)
	got, err := e.eng.CheckIn(e.ctx, pid, typed, booking.Provider)
	if err != nil || got.Status != booking.StatusAttended {
		t.Fatalf("check in: %v %s", err, got.Status)
	}
	_, err = e.eng.CheckIn(e.ctx, pid, b.Code, booking.Provider)
	wantErr(t, err, booking.ErrInvalidTransition)
	_, err = e.eng.MarkNoShow(e.ctx, pid, b.ID, booking.Provider)
	wantErr(t, err, booking.ErrNotStarted)
	_, err = e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: b.ID, Actor: booking.Provider})
	wantErr(t, err, booking.ErrInvalidTransition)

	at(2 * time.Hour)
	if got, err = e.eng.MarkNoShow(e.ctx, pid, b.ID, booking.Provider); err != nil || got.Status != booking.StatusNoShow {
		t.Fatalf("correction to no-show: %v", err)
	}
	if got, err = e.eng.MarkAttended(e.ctx, pid, b.ID, booking.Provider); err != nil || got.Status != booking.StatusAttended {
		t.Fatalf("correction to attended: %v", err)
	}
	_, err = e.eng.MarkNoShow(e.ctx, pid, b.ID, booking.Customer)
	wantErr(t, err, booking.ErrNotAllowed)

	at(8 * 24 * time.Hour)
	_, err = e.eng.MarkNoShow(e.ctx, pid, b.ID, booking.Provider)
	wantErr(t, err, booking.ErrCorrectionClosed)

	// Attendance never changes the count: no-shows still took the spots.
	if s := e.p.GetSlot(t, s.ID); s.BookedCount != 3 {
		t.Errorf("booked_count = %d", s.BookedCount)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE entity_id = $1 AND action = 'booking.correct'`, b.ID); n != 2 {
		t.Errorf("correction audit entries = %d, want 2", n)
	}
	_, err = e.eng.CheckIn(e.ctx, pid, "ZZZZZZZZ", booking.Provider)
	wantErr(t, err, booking.ErrNotFound)
}

// ---------------------------------------------------------------- CancelSlot

func TestCancelSlot(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	pid := e.p.Provider.ID
	s := e.p.Slot(t, svc, slotTime(0, 0))
	keep := e.mustBook(s, 2)
	gone := e.mustBook(s, 1)
	if _, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pid, BookingID: gone.ID, Actor: booking.Customer}); err != nil {
		t.Fatal(err)
	}
	other := e.mustBook(s, 4)

	_, err := e.eng.CancelSlot(e.ctx, booking.CancelSlotInput{ProviderID: pid, SlotID: s.ID, Actor: booking.Customer})
	wantErr(t, err, booking.ErrNotAllowed)

	affected, err := e.eng.CancelSlot(e.ctx, booking.CancelSlotInput{ProviderID: pid, SlotID: s.ID, Actor: booking.Provider, Reason: "Teacher is sick"})
	if err != nil {
		t.Fatal(err)
	}
	if len(affected) != 2 || affected[0].ID != keep.ID || affected[1].ID != other.ID {
		t.Fatalf("affected = %+v", affected)
	}
	for _, b := range affected {
		if b.Status != booking.StatusCancelled || b.CancelledBy != booking.ActorProvider || b.CancelReason != "Teacher is sick" || b.CustomerPhone == "" {
			t.Errorf("affected booking %+v", b)
		}
	}
	got := e.p.GetSlot(t, s.ID)
	if got.Status != "cancelled" || got.BookedCount != 0 || e.p.HasBlock(t, s.ID) {
		t.Errorf("slot status=%s booked=%d block=%v", got.Status, got.BookedCount, e.p.HasBlock(t, s.ID))
	}
	if n := e.count(`SELECT count(*) FROM notifications WHERE recipient = 'customer' AND kind = 'cancelled' AND message = 'Teacher is sick'`); n != 2 {
		t.Errorf("customer notifications = %d", n)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE entity = 'slot' AND entity_id = $1 AND action = 'slot.cancel'`, s.ID); n != 1 {
		t.Errorf("slot audit = %d", n)
	}

	_, err = e.book(s, 1)
	wantErr(t, err, booking.ErrSlotUnavailable)
	_, err = e.eng.CancelSlot(e.ctx, booking.CancelSlotInput{ProviderID: pid, SlotID: s.ID, Actor: booking.Provider})
	wantErr(t, err, booking.ErrSlotCancelled)

	started := e.p.Slot(t, svc, now0.Add(-30*time.Minute))
	_, err = e.eng.CancelSlot(e.ctx, booking.CancelSlotInput{ProviderID: pid, SlotID: started.ID, Actor: booking.Provider})
	wantErr(t, err, booking.ErrAlreadyStarted)
}

// ---------------------------------------------------------------- Tenancy

// Provider B can never read or change provider A's bookings (PLAN.md §6 rule 13).
func TestProviderIsolation(t *testing.T) {
	e := newEnv(t)
	svcA := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	slotA := e.p.Slot(t, svcA, slotTime(0, 0))
	bA := e.mustBook(slotA, 1)

	b := bookingtest.NewProvider(t, e.db)
	slotB := b.Slot(t, b.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute)), slotTime(1, 0))
	pidB := b.Provider.ID

	in := e.input(slotA, 1, booking.ViaOnline)
	in.ProviderID = pidB
	_, err := e.eng.Create(e.ctx, in)
	wantErr(t, err, booking.ErrNotFound)

	_, err = e.eng.Get(e.ctx, pidB, bA.ID)
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.FindByCode(e.ctx, pidB, bA.Code)
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: pidB, BookingID: bA.ID, Actor: booking.Provider})
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.Reschedule(e.ctx, booking.RescheduleInput{ProviderID: pidB, BookingID: bA.ID, NewSlotID: slotB.ID, Actor: booking.Provider})
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.Reschedule(e.ctx, booking.RescheduleInput{ProviderID: e.p.Provider.ID, BookingID: bA.ID, NewSlotID: slotB.ID, Actor: booking.Provider})
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.MarkNoShow(e.ctx, pidB, bA.ID, booking.Provider)
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.CheckIn(e.ctx, pidB, bA.Code, booking.Provider)
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.CancelSlot(e.ctx, booking.CancelSlotInput{ProviderID: pidB, SlotID: slotA.ID, Actor: booking.Provider})
	wantErr(t, err, booking.ErrNotFound)

	if got, _ := e.eng.Get(e.ctx, e.p.Provider.ID, bA.ID); got.Status != booking.StatusConfirmed {
		t.Errorf("A's booking changed: %s", got.Status)
	}
}

// The database refuses what the engine must never do, even if Go code is wrong.
func TestDatabaseGuards(t *testing.T) {
	e := newEnv(t)
	svc := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	s := e.p.Slot(t, svc, slotTime(0, 0))
	if _, err := e.db.Exec(e.ctx, `UPDATE slots SET booked_count = 2 WHERE id = $1`, s.ID); err == nil {
		t.Error("booked_count above capacity was accepted")
	}
	if _, err := e.db.Exec(e.ctx, `UPDATE slots SET booked_count = -1 WHERE id = $1`, s.ID); err == nil {
		t.Error("negative booked_count was accepted")
	}
	insert := `INSERT INTO busy_blocks (provider_id, resource_id, during, kind) VALUES ($1, $2, tstzrange($3, $4), 'time_off')`
	if _, err := e.db.Exec(e.ctx, insert, e.p.Provider.ID, e.p.Resource.ID, slotTime(0, 0), slotTime(1, 0)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(e.ctx, insert, e.p.Provider.ID, e.p.Resource.ID, slotTime(0, 30), slotTime(2, 0)); err == nil {
		t.Error("overlapping busy blocks were accepted")
	}
	other := bookingtest.NewProvider(t, e.db)
	if _, err := e.db.Exec(e.ctx, insert, other.Provider.ID, e.p.Resource.ID, slotTime(5, 0), slotTime(6, 0)); err == nil {
		t.Error("a busy block on another provider's resource was accepted")
	}
	if _, err := e.db.Exec(e.ctx, `DELETE FROM busy_blocks`); err != nil {
		t.Fatal(err)
	}
}
