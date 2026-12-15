package booking_test

import (
	"context"
	"errors"
	"math/rand/v2"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/store"
)

// Concurrency tests (PLAN.md §8.5). Run them before closing a milestone:
//
//	make test-race-engine   (go test -race -count=50 ./internal/booking/...)

// startTogether runs n functions at (nearly) the same moment.
func startTogether(n int, fn func(i int)) {
	var ready, done sync.WaitGroup
	start := make(chan struct{})
	ready.Add(n)
	for i := range n {
		done.Go(func() {
			ready.Done()
			<-start
			fn(i)
		})
	}
	ready.Wait()
	close(start)
	done.Wait()
}

// 100 people try to take the last spot of a class: exactly one gets it.
func TestConcurrentLastSpot(t *testing.T) {
	e := newEnv(t)
	slot := e.p.Slot(t, e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour)), slotTime(0, 0))
	for _, q := range []int{5, 5, 5, 4} { // 19 of 20
		e.mustBook(slot, q)
	}

	var won, full atomic.Int32
	var other sync.Map
	startTogether(100, func(i int) {
		_, err := e.book(slot, 1)
		switch {
		case err == nil:
			won.Add(1)
		case errors.Is(err, booking.ErrSlotFull):
			full.Add(1)
		default:
			other.Store(i, err)
		}
	})
	other.Range(func(_, err any) bool { t.Errorf("unexpected error: %v", err); return true })
	if won.Load() != 1 || full.Load() != 99 {
		t.Errorf("won=%d full=%d, want 1 and 99", won.Load(), full.Load())
	}
	if s := e.p.GetSlot(t, slot.ID); s.BookedCount != 20 {
		t.Errorf("booked_count = %d", s.BookedCount)
	}
}

// Haircut 10:00 and Beard trim 10:15 booked at the same moment: the
// provider can't be in two places, so exactly one succeeds.
func TestConcurrentOverlappingServices(t *testing.T) {
	e := newEnv(t)
	haircut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	beard := e.p.Service(t, bookingtest.Appointment("Beard trim", 15*time.Minute))

	for round := range 10 {
		at := slotTime(round, 0)
		slots := []store.Slot{e.p.Slot(t, haircut, at), e.p.Slot(t, beard, at.Add(15*time.Minute))}
		var won, taken atomic.Int32
		startTogether(10, func(i int) {
			_, err := e.book(slots[i%2], 1)
			switch {
			case err == nil:
				won.Add(1)
			case errors.Is(err, booking.ErrTimeTaken), errors.Is(err, booking.ErrSlotFull):
				taken.Add(1)
			default:
				t.Errorf("round %d: unexpected error: %v", round, err)
			}
		})
		if won.Load() != 1 || taken.Load() != 9 {
			t.Errorf("round %d: won=%d taken=%d, want 1 and 9", round, won.Load(), taken.Load())
		}
	}
}

// Many retries of the same form submit create one booking.
func TestConcurrentRetries(t *testing.T) {
	e := newEnv(t)
	slot := e.p.Slot(t, e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour)), slotTime(0, 0))
	in := e.input(slot, 2, booking.ViaOnline)

	var ids sync.Map
	var fresh atomic.Int32
	startTogether(20, func(i int) {
		c, err := e.eng.Create(e.ctx, in)
		if err != nil {
			t.Errorf("retry %d: %v", i, err)
			return
		}
		ids.Store(c.Booking.ID, true)
		if !c.Replayed {
			fresh.Add(1)
		}
	})
	n := 0
	ids.Range(func(_, _ any) bool { n++; return true })
	if n != 1 || fresh.Load() != 1 {
		t.Errorf("distinct bookings=%d, not replayed=%d; want 1 and 1", n, fresh.Load())
	}
	if s := e.p.GetSlot(t, slot.ID); s.BookedCount != 2 {
		t.Errorf("booked_count = %d", s.BookedCount)
	}
}

// Two bookings swap times back and forth at the same moment. With a
// careless lock order this deadlocks; ours always locks slots by ID.
func TestConcurrentSwapReschedules(t *testing.T) {
	e := newEnv(t)
	yoga := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	s1, s2 := e.p.Slot(t, yoga, slotTime(0, 0)), e.p.Slot(t, yoga, slotTime(2, 0))
	a, b := e.mustBook(s1, 1), e.mustBook(s2, 1)

	ctx, cancel := context.WithTimeout(e.ctx, 30*time.Second)
	defer cancel()
	moves := func(bk booking.Booking, from, to store.Slot) {
		for range 15 {
			if _, err := e.eng.Reschedule(ctx, booking.RescheduleInput{
				ProviderID: e.p.Provider.ID, BookingID: bk.ID, NewSlotID: to.ID, Actor: booking.Provider,
			}); err != nil {
				t.Errorf("move booking %d: %v", bk.ID, err)
				return
			}
			from, to = to, from
		}
	}
	startTogether(2, func(i int) {
		if i == 0 {
			moves(a, s1, s2)
		} else {
			moves(b, s2, s1)
		}
	})
	if c1, c2 := e.p.GetSlot(t, s1.ID).BookedCount, e.p.GetSlot(t, s2.ID).BookedCount; c1+c2 != 2 {
		t.Errorf("booked counts %d + %d, want 2 in total", c1, c2)
	}
}

// A random mix of creates, cancels and reschedules on a few overlapping
// times. Whatever wins, the invariants (checked by newEnv) must hold and
// nothing may fail except with an expected engine error.
func TestConcurrentMixedWorkload(t *testing.T) {
	e := newEnv(t)
	haircut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	beard := e.p.Service(t, bookingtest.Appointment("Beard trim", 15*time.Minute))
	yoga := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))

	var haircuts []store.Slot
	for m := 0; m < 120; m += 15 {
		haircuts = append(haircuts, e.p.Slot(t, haircut, slotTime(0, m)))
	}
	beards := []store.Slot{e.p.Slot(t, beard, slotTime(0, 10)), e.p.Slot(t, beard, slotTime(1, 5))}
	classes := []store.Slot{e.p.Slot(t, yoga, slotTime(4, 0)), e.p.Slot(t, yoga, slotTime(6, 0))}

	var mu sync.Mutex
	var made []booking.Booking
	expected := []error{
		booking.ErrTimeTaken, booking.ErrSlotFull, booking.ErrTooFewSpots,
		booking.ErrInvalidTransition, booking.ErrSameSlot, booking.ErrDifferentService,
	}
	check := func(err error) {
		if err == nil {
			return
		}
		for _, want := range expected {
			if errors.Is(err, want) {
				return
			}
		}
		if !strings.Contains(err.Error(), "too many times") {
			t.Errorf("unexpected error: %v", err)
		}
	}

	startTogether(16, func(i int) {
		rng := rand.New(rand.NewPCG(uint64(i), 42))
		for range 25 {
			switch op := rng.IntN(10); {
			case op < 5: // create
				var s store.Slot
				qty := 1
				switch rng.IntN(3) {
				case 0:
					s = haircuts[rng.IntN(len(haircuts))]
				case 1:
					s = beards[rng.IntN(len(beards))]
				default:
					s, qty = classes[rng.IntN(len(classes))], 1+rng.IntN(5)
				}
				c, err := e.book(s, qty)
				check(err)
				if err == nil {
					mu.Lock()
					made = append(made, c.Booking)
					mu.Unlock()
				}
			default: // cancel or reschedule something made earlier
				mu.Lock()
				if len(made) == 0 {
					mu.Unlock()
					continue
				}
				b := made[rng.IntN(len(made))]
				mu.Unlock()
				if op < 7 {
					_, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: e.p.Provider.ID, BookingID: b.ID, Actor: booking.Provider})
					check(err)
					continue
				}
				pool := haircuts
				if b.ServiceID == yoga.ID {
					pool = classes
				} else if b.ServiceID == beard.ID {
					pool = beards
				}
				_, err := e.eng.Reschedule(e.ctx, booking.RescheduleInput{
					ProviderID: e.p.Provider.ID, BookingID: b.ID, NewSlotID: pool[rng.IntN(len(pool))].ID, Actor: booking.Provider,
				})
				check(err)
			}
		}
	})
	if len(made) == 0 {
		t.Error("no booking succeeded at all")
	}
}

// The invariant check itself must catch a broken database, or every test
// above would pass vacuously.
func TestInvariantCheckCatchesProblems(t *testing.T) {
	e := newEnv(t)
	s := e.p.Slot(t, e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute)), slotTime(0, 0))
	e.mustBook(s, 1)

	if _, err := e.db.Exec(e.ctx, `UPDATE slots SET booked_count = 0 WHERE id = $1`, s.ID); err != nil {
		t.Fatal(err)
	}
	problems, err := booking.CheckInvariants(e.ctx, e.db)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(problems, "\n")
	for _, want := range []string{"booked_count matches active bookings", "empty slots don't hold time"} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
	if _, err := e.db.Exec(e.ctx, `UPDATE slots SET booked_count = 1 WHERE id = $1`, s.ID); err != nil {
		t.Fatal(err)
	}
}
