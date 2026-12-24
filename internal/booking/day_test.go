package booking_test

import (
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/store"
)

func (e *env) cancelDay(rs ...store.Resource) []booking.Booking {
	e.t.Helper()
	list, err := e.eng.CancelDay(e.ctx, e.dayInput(rs...))
	if err != nil {
		e.t.Fatal(err)
	}
	return list
}

// dayInput is the local day (Dhaka) of base.
func (e *env) dayInput(rs ...store.Resource) booking.CancelDayInput {
	in := booking.CancelDayInput{ProviderID: e.p.Provider.ID, Start: base.Add(-10 * time.Hour), End: base.Add(14 * time.Hour), Actor: booking.Provider, Reason: "I'm sick"}
	for _, r := range rs {
		in.ResourceIDs = append(in.ResourceIDs, r.ID)
	}
	return in
}

func TestCancelDay(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	class := e.p.Service(t, bookingtest.Ticket("Class", time.Hour))
	sumon := e.p.Person(t, "Sumon")
	e.p.Link(t, cut, sumon)
	late, early := e.mustBook(e.p.Slot(t, cut, slotTime(3, 0)), 1), e.mustBook(e.p.Slot(t, cut, slotTime(0, 0)), 1)
	free := e.p.Slot(t, cut, slotTime(1, 0))
	group := e.p.Slot(t, class, slotTime(5, 0))
	a, b := e.mustBook(group, 2), e.mustBook(group, 1)
	other := e.mustBook(e.p.SlotFor(t, cut, sumon, slotTime(0, 0)), 1)
	nextDay := e.mustBook(e.p.Slot(t, cut, slotTime(24, 0)), 1)

	list := e.cancelDay(e.p.Resource)
	var got []int64
	for _, x := range list {
		got = append(got, x.ID)
		if x.Status != booking.StatusCancelled || x.CancelledBy != booking.ActorProvider || x.CancelReason != "I'm sick" {
			t.Errorf("booking %d: %+v", x.ID, x)
		}
	}
	if want := []int64{early.ID, late.ID, a.ID, b.ID}; !slices.Equal(got, want) {
		t.Errorf("cancelled %v, want %v in order of time", got, want)
	}
	for _, x := range []booking.Booking{other, nextDay} {
		if cur, _ := e.eng.Get(e.ctx, x.ProviderID, x.ID); cur.Status != booking.StatusConfirmed {
			t.Errorf("booking %d of someone else or another day is %s", x.ID, cur.Status)
		}
	}
	for _, s := range []store.Slot{free, group} {
		_, err := e.book(s, 1)
		wantErr(t, err, booking.ErrTimeTaken)
	}
	if n := e.count(`SELECT count(*) FROM notifications WHERE recipient = 'customer' AND kind = 'cancelled'`); n != 4 {
		t.Errorf("%d customers told, want 4", n)
	}
	if again := e.cancelDay(e.p.Resource); len(again) != 0 {
		t.Errorf("a second tap cancelled %d", len(again))
	}
	_, err := e.eng.CancelDay(e.ctx, booking.CancelDayInput{ProviderID: e.p.Provider.ID + 1, ResourceIDs: []int64{e.p.Resource.ID}, Start: base, End: base.Add(time.Hour), Actor: booking.Provider})
	wantErr(t, err, booking.ErrNotFound)

	// Feeling better: opening the day again makes its times bookable.
	var off int64
	if err := e.db.QueryRow(e.ctx, `SELECT id FROM busy_blocks WHERE kind = 'time_off'`).Scan(&off); err != nil {
		t.Fatal(err)
	}
	if err := e.eng.RemoveTimeOff(e.ctx, e.p.Provider.ID, off, booking.Provider); err != nil {
		t.Fatal(err)
	}
	e.mustBook(free, 1)
	e.mustBook(group, 1)
}

// In the middle of the day, visits under way or checked in stay.
func TestCancelRestOfDay(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", time.Hour))
	params := bookingtest.Ticket("Class", time.Hour)
	params.MinNoticeMinutes = 0
	class := e.p.Service(t, params)
	done, running := e.mustBook(e.p.Slot(t, cut, slotTime(0, 0)), 1), e.mustBook(e.p.Slot(t, cut, slotTime(1, 30)), 1)
	group := e.p.Slot(t, class, slotTime(2, 30))
	here, coming := e.mustBook(group, 1), e.mustBook(group, 2)
	lunchFrom, lunchTo := slotTime(5, 0), slotTime(6, 0)
	if err := e.eng.AddTimeOff(e.ctx, booking.TimeOffInput{ProviderID: e.p.Provider.ID, ResourceIDs: []int64{e.p.Resource.ID}, Start: lunchFrom, End: lunchTo, Actor: booking.Provider}); err != nil {
		t.Fatal(err)
	}
	e.clk.Set(slotTime(2, 0).Add(20 * time.Second))
	if _, err := e.eng.MarkAttended(e.ctx, here.ProviderID, here.ID, booking.Provider); err != nil {
		t.Fatal(err)
	}
	list := e.cancelDay(e.p.Resource)
	if len(list) != 1 || list[0].ID != coming.ID {
		t.Errorf("cancelled %+v, want only the one still coming", list)
	}
	for _, x := range []booking.Booking{done, running} {
		if cur, _ := e.eng.Get(e.ctx, x.ProviderID, x.ID); cur.Status != booking.StatusConfirmed {
			t.Errorf("started visit is %s", cur.Status)
		}
	}
	if _, err := e.book(group, 1); err == nil {
		t.Error("a class on a cancelled day still takes bookings")
	}
	// The rest of the day is covered without a hole.
	if n := e.count(`SELECT extract(epoch FROM sum(upper(during) - lower(during)))::int FROM busy_blocks WHERE during && tstzrange($1, $2)`, slotTime(2, 0), slotTime(14, 0)); n != 45000 { // 1:30 to 14:00
		t.Errorf("%d seconds blocked, want 45000", n)
	}
	e.clk.Set(slotTime(15, 0))
	_, err := e.eng.CancelDay(e.ctx, e.dayInput(e.p.Resource))
	wantErr(t, err, booking.ErrAlreadyStarted)
}

func TestConcurrentCancelDay(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	sumon := e.p.Person(t, "Sumon")
	e.p.Link(t, cut, sumon)
	var slots []store.Slot
	for i := range 10 {
		slots = append(slots, e.p.Slot(t, cut, slotTime(0, 30*i)), e.p.SlotFor(t, cut, sumon, slotTime(0, 30*i)))
	}
	first := e.mustBook(slots[0], 1)
	startTogether(40, func(i int) {
		var err error
		switch {
		case i%20 == 0:
			_, err = e.eng.CancelDay(e.ctx, e.dayInput(sumon, e.p.Resource))
		case i%7 == 0:
			_, err = e.eng.Reschedule(e.ctx, booking.RescheduleInput{ProviderID: first.ProviderID, BookingID: first.ID, NewSlotID: slots[i%20].ID, Actor: booking.Provider})
		default:
			_, err = e.bookAny(slots[i%20], 1)
		}
		for _, fine := range []error{nil, booking.ErrTimeTaken, booking.ErrSlotFull, booking.ErrSlotUnavailable, booking.ErrSameSlot, booking.ErrInvalidTransition} {
			if errors.Is(err, fine) {
				return
			}
		}
		t.Errorf("%d: %v", i, err)
	})
	if n := e.count(`SELECT count(*) FROM bookings WHERE status = 'confirmed'`); n != 0 {
		t.Errorf("%d bookings left on a cancelled day", n)
	}
}

func TestCustomerLimits(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	phone := newPhone()
	try := func(i int, via booking.Via) (booking.Booking, error) {
		in := e.input(e.p.Slot(t, cut, slotTime(0, 30*i)), 1, via)
		in.Customer.Phone = phone
		c, err := e.eng.Create(e.ctx, in)
		return c.Booking, err
	}
	var mine []booking.Booking
	for i := range 3 {
		b, err := try(i, booking.ViaOnline)
		if err != nil {
			t.Fatal(err)
		}
		mine = append(mine, b)
	}
	_, err := try(3, booking.ViaOnline)
	wantErr(t, err, booking.ErrTooManyUpcoming)
	if _, err := try(4, booking.ViaProvider); err != nil { // the owner decides for themselves
		t.Fatal(err)
	}
	for _, b := range mine[:2] {
		if _, err := e.eng.Cancel(e.ctx, booking.CancelInput{ProviderID: b.ProviderID, BookingID: b.ID, Actor: booking.Customer}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := try(5, booking.ViaOnline); err != nil {
		t.Errorf("cancelled bookings still count: %v", err)
	}

	block := func(on bool) {
		t.Helper()
		if err := e.eng.SetPhoneBlocked(e.ctx, mine[2].ProviderID, mine[2].ID, on, booking.Provider); err != nil {
			t.Fatal(err)
		}
	}
	block(true)
	block(true)
	_, err = try(6, booking.ViaOnline)
	wantErr(t, err, booking.ErrPhoneBlocked)
	if _, err := try(7, booking.ViaProvider); err != nil {
		t.Error(err)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'customer.block'`); n != 1 {
		t.Errorf("%d audit entries, want 1", n)
	}
	block(false)
	if on, _ := e.eng.PhoneBlocked(e.ctx, mine[2].ProviderID, phone); on {
		t.Error("still blocked")
	}
}

// One phone number books many times at once, with different people.
func TestConcurrentCustomerLimit(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	phone := newPhone()
	var slots []store.Slot
	for range 12 {
		r := e.p.Person(t, "Barber")
		e.p.Link(t, cut, r)
		slots = append(slots, e.p.SlotFor(t, cut, r, slotTime(0, 0)))
	}
	var ok atomic.Int32
	startTogether(12, func(i int) {
		in := e.input(slots[i], 1, booking.ViaOnline)
		in.Customer.Phone = phone
		if _, err := e.eng.Create(e.ctx, in); err == nil {
			ok.Add(1)
		} else if !errors.Is(err, booking.ErrTooManyUpcoming) {
			t.Error(err)
		}
	})
	if ok.Load() != 3 {
		t.Errorf("%d bookings, want 3", ok.Load())
	}
}

func TestListsAndSearch(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	in := e.input(e.p.Slot(t, cut, slotTime(0, 0)), 1, booking.ViaOnline)
	in.Customer = booking.CustomerInput{Name: "100% Karim_Uddin", Phone: "+8801711222333"}
	c, err := e.eng.Create(e.ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	b := c.Booking
	tomorrow := e.mustBook(e.p.Slot(t, cut, slotTime(24, 0)), 1)
	day, err := e.eng.Between(e.ctx, b.ProviderID, base, base.Add(24*time.Hour))
	if err != nil || len(day) != 1 || day[0].ID != b.ID {
		t.Errorf("day: %+v %v", day, err)
	}
	for text, want := range map[string]int{
		"karim": 1, "0% ka": 1, "m_u": 1, "%": 1, "_": 1, "x_y": 0, "01711-222333": 1, "222 333": 1, "+8801711222333": 1,
		b.Code[:4] + " " + b.Code[4:]: 1, "": 0, "  ": 0, "\\": 0, "22": 0, "a\x00": 0,
	} {
		got, err := e.eng.Search(e.ctx, b.ProviderID, text)
		if err != nil || len(got) != want {
			t.Errorf("search %q: %d results, want %d (%v)", text, len(got), want, err)
		}
	}
	if got, _ := e.eng.Search(e.ctx, b.ProviderID+1, "karim"); len(got) != 0 {
		t.Error("found another business's customer")
	}
	page, err := e.eng.ExportPage(e.ctx, b.ProviderID, b.ID, 10)
	if err != nil || len(page) != 1 || page[0].ID != tomorrow.ID {
		t.Errorf("export after the first: %+v %v", page, err)
	}
}

func TestProviderTimes(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", time.Hour))
	now, soon, later := e.p.Slot(t, cut, slotTime(0, 0)), e.p.Slot(t, cut, slotTime(1, 0)), e.p.Slot(t, cut, slotTime(1, 30))
	e.p.Slot(t, cut, slotTime(-1, 0)) // over
	next := e.p.Slot(t, cut, slotTime(24, 0))
	e.clk.Set(slotTime(0, 20))
	times := func(from time.Time, moving *booking.Booking) []booking.OpenTime {
		t.Helper()
		got, err := e.eng.ProviderTimes(e.ctx, cut, from, from.Add(24*time.Hour), moving)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	day := slotTime(-2, 0)
	wantIDs(t, times(day, nil), now, soon, later)
	wantIDs(t, times(slotTime(24, 0), nil), next)
	c, err := e.eng.Create(e.ctx, e.input(soon, 1, booking.ViaProvider))
	if err != nil {
		t.Fatal(err)
	}
	wantIDs(t, times(day, nil), now, soon)         // full, and the page hides it
	wantIDs(t, times(day, &c.Booking), now, later) // moving frees its own time
}

func TestRemindAndMessage(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	b := e.mustBook(e.p.Slot(t, cut, slotTime(0, 0)), 1)
	got, err := e.eng.MarkReminded(e.ctx, b.ProviderID, b.ID, booking.Provider)
	if err != nil || got.RemindedAt == nil || !got.RemindedAt.Equal(e.clk.Now()) {
		t.Errorf("reminded %v %v", got.RemindedAt, err)
	}
	if _, err := e.eng.SendMessage(e.ctx, b.ProviderID, b.ID, " Bring a towel ", booking.Provider); err != nil {
		t.Fatal(err)
	}
	ups, _ := e.eng.CustomerUpdates(e.ctx, b.ProviderID, b.ID)
	if len(ups) != 1 || ups[0].Kind != "message" || ups[0].Message != "Bring a towel" {
		t.Errorf("updates %+v", ups)
	}
	_, err = e.eng.SendMessage(e.ctx, b.ProviderID, b.ID, "  ", booking.Provider)
	var bad *booking.InputError
	if !errors.As(err, &bad) {
		t.Errorf("empty message: %v", err)
	}
	_, err = e.eng.SendMessage(e.ctx, b.ProviderID+1, b.ID, "Hi", booking.Provider)
	wantErr(t, err, booking.ErrNotFound)
	_, err = e.eng.MarkReminded(e.ctx, b.ProviderID+1, b.ID, booking.Provider)
	wantErr(t, err, booking.ErrNotFound)
	wantErr(t, e.eng.SetPhoneBlocked(e.ctx, b.ProviderID+1, b.ID, true, booking.Provider), booking.ErrNotFound)
}

func TestAnonymize(t *testing.T) {
	e := newEnv(t)
	cut := e.p.Service(t, bookingtest.Appointment("Haircut", 30*time.Minute))
	b := e.mustBook(e.p.Slot(t, cut, slotTime(0, 0)), 1)
	keep := e.mustBook(e.p.Slot(t, cut, slotTime(24*30, 0)), 1)
	if _, err := e.eng.SendMessage(e.ctx, b.ProviderID, b.ID, "Hi Rahim", booking.Provider); err != nil {
		t.Fatal(err)
	}
	wantErr(t, e.eng.AnonymizeCustomer(e.ctx, b.ProviderID, b.CustomerID, booking.Provider), booking.ErrHasBookings)
	wantErr(t, e.eng.AnonymizeCustomer(e.ctx, b.ProviderID+1, b.CustomerID, booking.Provider), booking.ErrNotFound)

	// customers.updated_at is the database's own time, so look from far ahead.
	future := time.Now().AddDate(3, 0, 0)
	e.clk.Set(future)
	if n, err := e.eng.AnonymizeInactive(e.ctx, base.Add(time.Hour)); n != 0 || err != nil {
		t.Errorf("a recent customer was removed: %d %v", n, err)
	}
	if n, err := e.eng.AnonymizeInactive(e.ctx, future.AddDate(-1, 0, 0)); n != 2 || err != nil {
		t.Errorf("removed %d, want 2 (%v)", n, err)
	}
	got, err := e.eng.Get(e.ctx, b.ProviderID, b.ID)
	if err != nil || got.CustomerPhone != "" || got.CustomerName != "Deleted customer" || got.ServiceName != "Haircut" {
		t.Errorf("%+v %v", got, err)
	}
	if n := e.count(`SELECT count(*) FROM notifications WHERE message <> ''`); n != 0 {
		t.Error("a message is left")
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'customer.anonymize'`); n != 2 {
		t.Errorf("%d audit entries", n)
	}
	_ = keep
}
