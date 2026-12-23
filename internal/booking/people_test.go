package booking_test

import (
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/store"
)

// Several people or places in one business (PLAN.md §2).

func (e *env) bookAny(slot store.Slot, qty int) (booking.Booking, error) {
	in := e.input(slot, qty, booking.ViaOnline)
	in.AnyResource = true
	c, err := e.eng.Create(e.ctx, in)
	return c.Booking, err
}

// slots gives every resource a slot at the same time.
func (e *env) slots(svc store.Service, at time.Time, rs ...store.Resource) []store.Slot {
	var out []store.Slot
	for _, r := range rs {
		out = append(out, e.p.SlotFor(e.t, svc, r, at))
	}
	return out
}

// Two barbers: a haircut and a beard trim can overlap, a third can't, and
// each barber still does one thing at a time.
func TestTwoBarbers(t *testing.T) {
	e := newEnv(t)
	karim, rahim := e.p.Resource, e.p.Person(t, "Rahim")
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	beard := e.p.Service(t, bookingtest.Appointment("Beard trim", 15*time.Minute))
	e.p.Link(t, cut, rahim)
	e.p.Link(t, beard, rahim)
	ten := e.slots(cut, slotTime(0, 0), karim, rahim)
	quarter := e.slots(beard, slotTime(0, 15), karim, rahim)

	a, err := e.bookAny(ten[0], 1)
	if err != nil {
		t.Fatal(err)
	}
	b, err := e.bookAny(quarter[0], 1)
	if err != nil {
		t.Fatalf("the other barber is free: %v", err)
	}
	if a.ResourceID == b.ResourceID || b.ResourceName == "" {
		t.Errorf("booked %d and %d (%q)", a.ResourceID, b.ResourceID, b.ResourceName)
	}
	_, err = e.bookAny(ten[0], 1)
	if !errors.Is(err, booking.ErrTimeTaken) && !errors.Is(err, booking.ErrSlotFull) {
		t.Errorf("third booking: %v", err)
	}
	// Asking for one person never gives another.
	noon := e.slots(cut, slotTime(2, 0), karim, rahim)
	e.mustBook(noon[0], 1)
	_, err = e.book(noon[0], 1)
	wantErr(t, err, booking.ErrSlotFull)
	if got := e.p.GetSlot(t, noon[1].ID).BookedCount; got != 0 {
		t.Errorf("Rahim got a booking meant for Karim")
	}
}

// Three barbers, 40 customers at the same moment: exactly three get in.
func TestConcurrentAnyAvailable(t *testing.T) {
	e := newEnv(t)
	people := []store.Resource{e.p.Resource, e.p.Person(t, "B"), e.p.Person(t, "C")}
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	e.p.Link(t, cut, people...)
	ten := e.slots(cut, slotTime(0, 0), people...)

	var wg sync.WaitGroup
	var mu sync.Mutex
	won := map[int64]int{}
	for i := range 40 {
		in := e.input(ten[i%3], 1, booking.ViaOnline)
		in.AnyResource = true
		wg.Go(func() {
			c, err := e.eng.Create(e.ctx, in)
			mu.Lock()
			defer mu.Unlock()
			switch {
			case err == nil:
				won[c.Booking.ResourceID]++
			case !errors.Is(err, booking.ErrSlotFull) && !errors.Is(err, booking.ErrTimeTaken):
				t.Errorf("unexpected error: %v", err)
			}
		})
	}
	wg.Wait()
	if len(won) != 3 || won[people[0].ID] != 1 || won[people[1].ID] != 1 || won[people[2].ID] != 1 {
		t.Errorf("bookings per person: %v", won)
	}
}

// The same form sent many times at once is one booking, even though retries
// may try different people.
func TestConcurrentRetriesAnyAvailable(t *testing.T) {
	e := newEnv(t)
	people := []store.Resource{e.p.Resource, e.p.Person(t, "B"), e.p.Person(t, "C")}
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	e.p.Link(t, cut, people...)
	ten := e.slots(cut, slotTime(0, 0), people...)
	in := e.input(ten[0], 1, booking.ViaOnline)
	in.AnyResource = true

	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			if _, err := e.eng.Create(e.ctx, in); err != nil {
				t.Errorf("retry: %v", err)
			}
		})
	}
	wg.Wait()
	if n := e.count(`SELECT count(*) FROM bookings`); n != 1 {
		t.Errorf("%d bookings", n)
	}
}

func TestAnyAvailableSharesWork(t *testing.T) {
	e := newEnv(t)
	rahim := e.p.Person(t, "Rahim")
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	e.p.Link(t, cut, rahim)
	per := map[int64]int{}
	for h := range 4 {
		b, err := e.bookAny(e.slots(cut, slotTime(h, 0), e.p.Resource, rahim)[0], 1)
		if err != nil {
			t.Fatal(err)
		}
		per[b.ResourceID]++
	}
	if per[rahim.ID] != 2 {
		t.Errorf("bookings per person: %v", per)
	}
}

// One turf, several games: they share the turf. A second turf is separate.
func TestTurfs(t *testing.T) {
	e := newEnv(t)
	turfB := e.p.Person(t, "Turf B")
	football := e.p.Service(t, bookingtest.Appointment("Football", 2*time.Hour))
	cricket := e.p.Service(t, bookingtest.Appointment("Cricket", time.Hour))
	e.p.Link(t, football, turfB)

	e.mustBook(e.p.Slot(t, football, slotTime(0, 0)), 1)
	_, err := e.book(e.p.Slot(t, cricket, slotTime(1, 0)), 1)
	wantErr(t, err, booking.ErrTimeTaken)
	e.mustBook(e.p.SlotFor(t, football, turfB, slotTime(0, 0)), 1)
}

// Two teachers with a class each at the same time: a group stays together.
func TestAnyAvailableGroups(t *testing.T) {
	e := newEnv(t)
	second := e.p.Person(t, "Second teacher")
	p := bookingtest.Ticket("Yoga", time.Hour)
	p.Capacity, p.MaxPerBooking = 5, 5
	yoga := e.p.Service(t, p)
	e.p.Link(t, yoga, second)
	s := e.slots(yoga, slotTime(0, 0), e.p.Resource, second)
	e.mustBook(s[0], 4)
	e.mustBook(s[1], 2)

	_, err := e.bookAny(s[0], 4)
	var few *booking.TooFewSpotsError
	if !errors.As(err, &few) || few.Left != 3 {
		t.Fatalf("got %v, want 3 spots left", err)
	}
	if b, err := e.bookAny(s[0], 3); err != nil || b.ResourceID != second.ID {
		t.Fatalf("group of 3: %+v, %v", b, err)
	}
	if got := booking.AnyOf(e.openTimes(yoga)); len(got) != 1 || got[0].Left != 1 {
		t.Errorf("open times %+v", got)
	}
}

func TestWhoDoesWhat(t *testing.T) {
	e := newEnv(t)
	rahim := e.p.Person(t, "Rahim")
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	e.p.Link(t, cut, rahim)
	s := e.slots(cut, slotTime(0, 0), e.p.Resource, rahim)
	if n := len(e.openTimes(cut)); n != 2 {
		t.Fatalf("%d open times", n)
	}

	// Rahim stops doing haircuts: his time is gone, for everyone.
	if _, err := e.p.Q.UnlinkServiceResource(e.ctx, store.UnlinkServiceResourceParams{
		ProviderID: e.p.Provider.ID, ServiceID: cut.ID, ResourceID: rahim.ID,
	}); err != nil {
		t.Fatal(err)
	}
	wantIDs(t, e.openTimes(cut), s[0])
	_, err := e.book(s[1], 1)
	wantErr(t, err, booking.ErrSlotUnavailable)
	if b, err := e.bookAny(s[1], 1); err != nil || b.ResourceID != e.p.Resource.ID {
		t.Errorf("any: %+v, %v", b, err)
	}

	// A business can't link someone else's person.
	other := bookingtest.NewProvider(t, e.db)
	if err := e.p.Q.LinkServiceResource(e.ctx, store.LinkServiceResourceParams{
		ProviderID: e.p.Provider.ID, ServiceID: cut.ID, ResourceID: other.Resource.ID,
	}); err == nil {
		t.Error("linked another business's person")
	}
}

func TestMoveBetweenPeople(t *testing.T) {
	e := newEnv(t)
	rahim := e.p.Person(t, "Rahim")
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	e.p.Link(t, cut, rahim)
	ten := e.slots(cut, slotTime(0, 0), e.p.Resource, rahim)
	noon := e.slots(cut, slotTime(2, 0), e.p.Resource, rahim)
	b := e.mustBook(ten[1], 1) // with Rahim
	move := func(to store.Slot, anyone bool) (booking.Booking, error) {
		return e.eng.Reschedule(e.ctx, booking.RescheduleInput{
			ProviderID: b.ProviderID, BookingID: b.ID, NewSlotID: to.ID, AnyResource: anyone, Actor: booking.Customer,
		})
	}

	_, err := move(ten[0], true)
	wantErr(t, err, booking.ErrSameSlot)
	if got, err := move(noon[0], true); err != nil || got.ResourceID != rahim.ID {
		t.Fatalf("any keeps the same person when free: %+v, %v", got, err)
	}
	if got, err := move(ten[0], false); err != nil || got.ResourceID != e.p.Resource.ID {
		t.Fatalf("to Karim: %+v, %v", got, err)
	}
	// Karim is taken at noon, so "any" goes to Rahim.
	e.mustBook(noon[0], 1)
	if got, err := move(noon[0], true); err != nil || got.ResourceID != rahim.ID {
		t.Fatalf("any: %+v, %v", got, err)
	}
}

// Swaps and "any" bookings across people at full speed: no deadlock, no
// double booking (checked by the invariants).
func TestConcurrentPeopleMixedWorkload(t *testing.T) {
	e := newEnv(t)
	people := []store.Resource{e.p.Resource, e.p.Person(t, "B"), e.p.Person(t, "C")}
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	beard := e.p.Service(t, bookingtest.Appointment("Beard trim", 15*time.Minute))
	e.p.Link(t, cut, people...)
	e.p.Link(t, beard, people...)
	var all []store.Slot
	for q := range 6 {
		all = append(all, e.slots(beard, slotTime(0, 15*q), people...)...)
		if q%2 == 0 {
			all = append(all, e.slots(cut, slotTime(0, 15*q), people...)...)
		}
	}
	expected := []error{booking.ErrSlotFull, booking.ErrTimeTaken, booking.ErrSameSlot, booking.ErrDifferentService, booking.ErrInvalidTransition}
	check := func(what string, err error) {
		if err == nil {
			return
		}
		for _, x := range expected {
			if errors.Is(err, x) {
				return
			}
		}
		t.Errorf("%s: %v", what, err)
	}
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Go(func() {
			b, err := e.bookAny(all[i%len(all)], 1)
			check("book", err)
			if err != nil {
				return
			}
			_, err = e.eng.Reschedule(e.ctx, booking.RescheduleInput{
				ProviderID: b.ProviderID, BookingID: b.ID, NewSlotID: all[(i*7+3)%len(all)].ID, AnyResource: i%2 == 0, Actor: booking.Customer,
			})
			check("move", err)
			if i%3 == 0 {
				_, err = e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: b.ProviderID, BookingID: b.ID, Actor: booking.Customer})
				check(fmt.Sprint("cancel ", i), err)
			}
		})
	}
	wg.Wait()
}

func TestTimeOff(t *testing.T) {
	e := newEnv(t)
	rahim := e.p.Person(t, "Rahim")
	yoga := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	e.p.Link(t, cut, rahim)
	class := e.p.Slot(t, yoga, slotTime(0, 0))
	pid := e.p.Provider.ID
	off := func(from, to time.Time, who ...store.Resource) error {
		in := booking.TimeOffInput{ProviderID: pid, Start: from, End: to, Actor: booking.Provider}
		for _, r := range who {
			in.ResourceIDs = append(in.ResourceIDs, r.ID)
		}
		return e.eng.AddTimeOff(e.ctx, in)
	}

	// An empty class gives way, and comes back when the time off is removed.
	if err := off(slotTime(-1, 0), slotTime(3, 0), e.p.Resource); err != nil {
		t.Fatal(err)
	}
	if e.p.HasBlock(t, class.ID) || len(e.openTimes(yoga)) != 0 {
		t.Error("the class is still offered during time off")
	}
	list, err := e.p.Q.ListTimeOff(e.ctx, store.ListTimeOffParams{ProviderID: pid, Now: now0})
	if err != nil || len(list) != 1 {
		t.Fatalf("time off: %v, %v", list, err)
	}
	other := bookingtest.NewProvider(t, e.db)
	wantErr(t, e.eng.RemoveTimeOff(e.ctx, other.Provider.ID, list[0].ID, booking.Provider), booking.ErrNotFound)
	if err := e.eng.RemoveTimeOff(e.ctx, pid, list[0].ID, booking.Provider); err != nil {
		t.Fatal(err)
	}
	if !e.p.HasBlock(t, class.ID) || len(e.openTimes(yoga)) != 1 {
		t.Error("the class did not come back")
	}

	// A booking is in the way: nobody gets time off, and the owner sees who.
	b := e.mustBook(e.p.SlotFor(t, cut, rahim, slotTime(5, 0)), 1)
	err = off(slotTime(4, 0), slotTime(6, 0), e.p.Resource, rahim)
	var clash *booking.TimeOffConflictError
	if !errors.As(err, &clash) || len(clash.Bookings) != 1 || clash.Bookings[0].ID != b.ID {
		t.Fatalf("got %v", err)
	}
	if n := e.count(`SELECT count(*) FROM busy_blocks WHERE kind = 'time_off'`); n != 0 {
		t.Errorf("%d time off blocks left behind", n)
	}
	wantErr(t, off(slotTime(4, 0), slotTime(6, 0), other.Resource), booking.ErrNotFound)
	if err := off(slotTime(4, 0), slotTime(6, 0), e.p.Resource); err != nil {
		t.Fatal(err)
	}
	wantErr(t, off(slotTime(5, 0), slotTime(7, 0), e.p.Resource), booking.ErrTimeTaken)
}

func TestCancelSlotOnlyIfEmpty(t *testing.T) {
	e := newEnv(t)
	yoga := e.p.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	slot := e.p.Slot(t, yoga, slotTime(0, 0))
	b := e.mustBook(slot, 1)
	in := booking.CancelSlotInput{ProviderID: b.ProviderID, SlotID: slot.ID, Actor: booking.Provider, OnlyIfEmpty: true}
	_, err := e.eng.CancelSlot(e.ctx, in)
	wantErr(t, err, booking.ErrHasBookings)
	if _, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: b.ProviderID, BookingID: b.ID, Actor: booking.Customer}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.eng.CancelSlot(e.ctx, in); err != nil {
		t.Fatal(err)
	}
}
