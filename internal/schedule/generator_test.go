package schedule_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/booking"
	"bookingapp/internal/booking/bookingtest"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

// Mon 2 March 2026, 10:00 in Dhaka (UTC+6, no DST).
var now0 = time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC)

type env struct {
	t   *testing.T
	ctx context.Context
	db  *pgxpool.Pool
	clk *clock.Fake
	gen *schedule.Generator
	eng *booking.Engine
	p   bookingtest.Provider
}

func newEnv(t *testing.T) *env {
	t.Helper()
	t.Parallel()
	db := dbtest.New(t)
	clk := clock.NewFake(now0)
	eng, err := booking.New(booking.Config{DB: db, Clock: clk, TokenKey: bookingtest.TokenKey})
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, ctx: context.Background(), db: db, clk: clk, gen: schedule.NewGenerator(db, clk), eng: eng, p: bookingtest.NewProvider(t, db)}
	t.Cleanup(func() {
		bookingtest.AssertInvariants(t, db)
		// Only a switch for one day closes a time that has bookings.
		if n := bookingtest.Count(t, db, `SELECT count(*) FROM slots s WHERE status = 'closed' AND booked_count > 0 AND NOT EXISTS (
			SELECT 1 FROM day_offs d WHERE d.service_id = s.service_id AND d.resource_id = s.resource_id AND d.day = (s.start_time AT TIME ZONE 'Asia/Dhaka')::date)`); n != 0 {
			t.Errorf("%d closed slots still have bookings", n)
		}
	})
	return e
}

// dhaka returns the instant for a local Dhaka date and time.
func dhaka(month time.Month, day, h, m int) time.Time {
	return time.Date(2026, month, day, h-6, m, 0, 0, time.UTC)
}

func (e *env) rule(svc store.Service, wd time.Weekday, from, to int) store.AvailabilityRule {
	e.t.Helper()
	r, err := e.p.Q.CreateAvailabilityRule(e.ctx, store.CreateAvailabilityRuleParams{
		ProviderID: e.p.Provider.ID, ServiceID: svc.ID, Weekday: int16(wd),
		StartMinute: int16(from), EndMinute: int16(to),
	})
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) sync(svc store.Service) schedule.Result {
	e.t.Helper()
	res, err := e.gen.SyncService(e.ctx, e.p.Provider.ID, svc.ID, booking.Provider)
	if err != nil {
		e.t.Fatalf("sync: %v", err)
	}
	return res
}

func (e *env) slotAt(svc store.Service, at time.Time) store.Slot {
	e.t.Helper()
	var id int64
	if err := e.db.QueryRow(e.ctx, `SELECT id FROM slots WHERE service_id = $1 AND start_time = $2`, svc.ID, at).Scan(&id); err != nil {
		e.t.Fatalf("no slot at %v: %v", at, err)
	}
	return e.p.GetSlot(e.t, id)
}

func (e *env) count(sql string, args ...any) int {
	e.t.Helper()
	return bookingtest.Count(e.t, e.db, sql, args...)
}

func (e *env) book(slot store.Slot) (booking.Created, error) {
	return e.eng.Create(e.ctx, booking.CreateInput{
		ProviderID: e.p.Provider.ID, SlotID: slot.ID, Quantity: 1, Via: booking.ViaOnline,
		Customer:       booking.CustomerInput{Name: "Rahim", Phone: "+8801711111111"},
		IdempotencyKey: "key-" + slot.StartTime.Format("20060102T1504") + "-0000",
	})
}

// A barber open Sat–Thu 10:00–12:00 (Friday is the weekend in Bangladesh).
func (e *env) barber(maxAdvanceDays int32) store.Service {
	p := bookingtest.Appointment("Haircut", 30*time.Minute)
	p.MaxAdvanceDays = maxAdvanceDays
	svc := e.p.Service(e.t, p)
	for _, wd := range []time.Weekday{time.Saturday, time.Sunday, time.Monday, time.Tuesday, time.Wednesday, time.Thursday} {
		e.rule(svc, wd, 10*60, 12*60)
	}
	return svc
}

func TestSyncCreatesSlotsAndIsIdempotent(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(7)

	res := e.sync(svc)
	// Today: 10:30, 11:00, 11:30 (10:00 is now, so not offered). Then
	// 3–10 March (7 days + 1 of margin) minus Friday 6th: 7 days × 4.
	if res.Created != 31 || res.Closed+res.Reopened+res.Updated != 0 || len(res.Conflicts) != 0 {
		t.Fatalf("first sync: %+v", res)
	}
	if n := e.count(`SELECT count(*) FROM slots WHERE service_id = $1 AND start_time::date = '2026-03-06'`, svc.ID); n != 0 {
		t.Errorf("%d slots on Friday", n)
	}
	s := e.slotAt(svc, dhaka(3, 3, 10, 0))
	if !s.EndTime.Equal(dhaka(3, 3, 10, 30)) || s.Capacity != 1 || s.Origin != "rule" || s.Status != "open" || e.p.HasBlock(t, s.ID) {
		t.Errorf("slot %+v", s)
	}

	again := e.sync(svc)
	if again.Created+again.Closed+again.Reopened+again.Updated+again.Blocked != 0 {
		t.Errorf("second sync changed something: %+v", again)
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'slots.sync'`); n != 1 {
		t.Errorf("audit entries = %d, want 1 (a no-op sync writes none)", n)
	}
}

func TestSyncRuleChange(t *testing.T) {
	e := newEnv(t)
	p := bookingtest.Appointment("Haircut", 30*time.Minute)
	p.MaxAdvanceDays = 7
	svc := e.p.Service(t, p)
	tue := e.rule(svc, time.Tuesday, 10*60, 12*60)
	e.sync(svc)

	booked := e.slotAt(svc, dhaka(3, 3, 11, 0))
	if _, err := e.book(booked); err != nil {
		t.Fatal(err)
	}

	// Tuesday moves to the afternoon.
	if _, err := e.p.Q.DeleteAvailabilityRule(e.ctx, store.DeleteAvailabilityRuleParams{ID: tue.ID, ProviderID: e.p.Provider.ID}); err != nil {
		t.Fatal(err)
	}
	e.rule(svc, time.Tuesday, 14*60, 15*60)
	res := e.sync(svc)
	// Two Tuesdays in range (3rd and 10th): 4+4 old slots, one booked.
	if res.Closed != 7 || res.Created != 4 || len(res.Conflicts) != 1 {
		t.Fatalf("after change: %+v", res)
	}
	if c := res.Conflicts[0]; c.SlotID != booked.ID || c.Booked != 1 {
		t.Errorf("conflict %+v", c)
	}
	if s := e.p.GetSlot(t, booked.ID); s.Status != "open" || s.BookedCount != 1 {
		t.Errorf("booked slot was touched: %+v", s)
	}
	_, err := e.book(e.slotAt(svc, dhaka(3, 10, 10, 0)))
	if !errors.Is(err, booking.ErrSlotUnavailable) {
		t.Errorf("closed slot bookable: %v", err)
	}

	// And back: the closed slots reopen instead of being duplicated.
	e.rule(svc, time.Tuesday, 10*60, 12*60)
	res = e.sync(svc)
	if res.Reopened != 7 || res.Created != 0 || len(res.Conflicts) != 0 {
		t.Errorf("after restoring: %+v", res)
	}
}

// Settings changes apply to future empty slots only (PLAN.md §6 rule 9).
func TestSyncSettingsChange(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(3)
	e.sync(svc)
	booked := e.slotAt(svc, dhaka(3, 3, 10, 0))
	if _, err := e.book(booked); err != nil {
		t.Fatal(err)
	}

	if _, err := e.db.Exec(e.ctx, `UPDATE services SET buffer_after_minutes = 10 WHERE id = $1`, svc.ID); err != nil {
		t.Fatal(err)
	}
	res := e.sync(svc)
	if res.Updated == 0 || res.Created != 0 {
		t.Errorf("sync: %+v", res)
	}
	if s := e.p.GetSlot(t, booked.ID); !s.BusyUntil.Equal(s.EndTime) {
		t.Errorf("booked slot changed: busy until %v", s.BusyUntil)
	}
	if s := e.slotAt(svc, dhaka(3, 3, 11, 0)); !s.BusyUntil.Equal(s.EndTime.Add(10 * time.Minute)) {
		t.Errorf("empty slot not updated: busy until %v, end %v", s.BusyUntil, s.EndTime)
	}
}

func TestSyncTicketReservesTime(t *testing.T) {
	e := newEnv(t)
	p := bookingtest.Ticket("Evening yoga", time.Hour)
	p.MaxAdvanceDays = 14
	svc := e.p.Service(t, p)
	e.rule(svc, time.Tuesday, 18*60, 19*60) // one session

	// The teacher is away on Tuesday 10 March.
	if err := e.eng.AddTimeOff(e.ctx, booking.TimeOffInput{ProviderID: e.p.Provider.ID, ResourceIDs: []int64{e.p.Resource.ID}, Start: dhaka(3, 10, 0, 0), End: dhaka(3, 11, 0, 0), Note: "Away", Actor: booking.Provider}); err != nil {
		t.Fatal(err)
	}
	res := e.sync(svc)
	if res.Created != 3 || res.Blocked != 1 {
		t.Fatalf("sync: %+v", res)
	}
	away := e.slotAt(svc, dhaka(3, 10, 18, 0))
	if !e.p.HasBlock(t, e.slotAt(svc, dhaka(3, 3, 18, 0)).ID) || e.p.HasBlock(t, away.ID) {
		t.Error("classes should block their time, except where the teacher is away")
	}
	if _, err := e.book(away); !errors.Is(err, booking.ErrTimeTaken) {
		t.Errorf("class during time off: %v", err)
	}

	// Time off removed: the next sync gives the class its time back.
	if _, err := e.db.Exec(e.ctx, `DELETE FROM busy_blocks WHERE kind = 'time_off'`); err != nil {
		t.Fatal(err)
	}
	if res := e.sync(svc); res.Blocked != 0 || !e.p.HasBlock(t, away.ID) {
		t.Errorf("after time off removed: %+v, has block %v", res, e.p.HasBlock(t, away.ID))
	}
}

func TestSyncArchivedServiceClosesEmptySlots(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(3)
	e.sync(svc)
	booked := e.slotAt(svc, dhaka(3, 3, 10, 0))
	if _, err := e.book(booked); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(e.ctx, `UPDATE services SET archived_at = now() WHERE id = $1`, svc.ID); err != nil {
		t.Fatal(err)
	}
	res := e.sync(svc)
	if res.Created != 0 || len(res.Conflicts) != 1 || res.Closed == 0 {
		t.Errorf("sync: %+v", res)
	}
	if n := e.count(`SELECT count(*) FROM slots WHERE service_id = $1 AND status = 'open'`, svc.ID); n != 1 {
		t.Errorf("%d open slots, want only the booked one", n)
	}
}

func TestSyncRollsForward(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(3)
	e.sync(svc)
	last := func() time.Time {
		var t0 time.Time
		if err := e.db.QueryRow(e.ctx, `SELECT max(start_time) FROM slots WHERE service_id = $1`, svc.ID).Scan(&t0); err != nil {
			t.Fatal(err)
		}
		return t0
	}
	before := last()
	if !before.Equal(dhaka(3, 6-1, 11, 30)) { // Thu 5th; Fri 6th is closed
		t.Errorf("horizon ends %v", before.In(time.FixedZone("BDT", 6*3600)))
	}
	pastCount := e.count(`SELECT count(*) FROM slots WHERE service_id = $1`, svc.ID)

	e.clk.Set(now0.Add(3 * 24 * time.Hour)) // Thursday
	res := e.sync(svc)
	if res.Created == 0 || res.Closed != 0 || !last().After(before) {
		t.Errorf("roll forward: %+v, horizon %v → %v", res, before, last())
	}
	if n := e.count(`SELECT count(*) FROM slots WHERE service_id = $1`, svc.ID); n != pastCount+res.Created {
		t.Errorf("old slots changed: %d → %d (+%d)", pastCount, n, res.Created)
	}
}

func TestSyncLeavesCancelledAndManualSlots(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(3)
	manual, err := e.gen.AddSlot(e.ctx, e.p.Provider.ID, svc.ID, e.p.Resource.ID, dhaka(3, 3, 11, 0), booking.Provider)
	if err != nil {
		t.Fatal(err)
	}
	e.sync(svc)
	if s := e.slotAt(svc, dhaka(3, 3, 11, 0)); s.ID != manual.ID || s.Origin != "manual" {
		t.Errorf("manual slot replaced: %+v", s)
	}

	sick := e.slotAt(svc, dhaka(3, 4, 10, 0))
	if _, err := e.eng.CancelSlot(e.ctx, booking.CancelSlotInput{ProviderID: e.p.Provider.ID, SlotID: sick.ID, Actor: booking.Provider, Reason: "Sick"}); err != nil {
		t.Fatal(err)
	}
	if res := e.sync(svc); res.Reopened+res.Created != 0 {
		t.Errorf("sync brought something back: %+v", res)
	}
	if s := e.p.GetSlot(t, sick.ID); s.Status != "cancelled" {
		t.Errorf("cancelled slot is %s", s.Status)
	}
}

func TestAddSlot(t *testing.T) {
	e := newEnv(t)
	workshop := e.p.Service(t, bookingtest.Ticket("Workshop", 3*time.Hour))
	at := dhaka(3, 14, 15, 0)
	s, err := e.gen.AddSlot(e.ctx, e.p.Provider.ID, workshop.ID, e.p.Resource.ID, at, booking.Provider)
	if err != nil {
		t.Fatal(err)
	}
	if s.Origin != "manual" || !e.p.HasBlock(t, s.ID) {
		t.Errorf("slot %+v, block %v", s, e.p.HasBlock(t, s.ID))
	}
	if n := e.count(`SELECT count(*) FROM audit_log WHERE action = 'slot.create' AND entity_id = $1`, s.ID); n != 1 {
		t.Errorf("audit entries = %d", n)
	}
	_, err = e.gen.AddSlot(e.ctx, e.p.Provider.ID, workshop.ID, e.p.Resource.ID, at, booking.Provider)
	if !errors.Is(err, schedule.ErrSlotExists) {
		t.Errorf("duplicate: %v", err)
	}
	other := e.p.Service(t, bookingtest.Ticket("Talk", time.Hour))
	_, err = e.gen.AddSlot(e.ctx, e.p.Provider.ID, other.ID, e.p.Resource.ID, at.Add(time.Hour), booking.Provider)
	if !errors.Is(err, booking.ErrTimeTaken) {
		t.Errorf("overlapping event: %v", err)
	}
	_, err = e.gen.AddSlot(e.ctx, e.p.Provider.ID, workshop.ID, e.p.Resource.ID, now0.Add(-time.Hour), booking.Provider)
	if !errors.Is(err, schedule.ErrInPast) {
		t.Errorf("past: %v", err)
	}
	stranger := bookingtest.NewProvider(t, e.db)
	_, err = e.gen.AddSlot(e.ctx, stranger.Provider.ID, workshop.ID, stranger.Resource.ID, at, booking.Provider)
	if !errors.Is(err, schedule.ErrNotFound) {
		t.Errorf("other provider's service: %v", err)
	}
}

// A booking racing a sync that removes its time: either the booking wins
// (the slot stays open and is reported as a conflict) or the sync wins (the
// booking is refused). A booked slot is never closed.
func TestSyncRacesBookings(t *testing.T) {
	e := newEnv(t)
	p := bookingtest.Appointment("Haircut", 30*time.Minute)
	p.MaxAdvanceDays = 7
	svc := e.p.Service(t, p)
	rule := e.rule(svc, time.Tuesday, 10*60, 12*60)
	e.sync(svc)
	if _, err := e.p.Q.DeleteAvailabilityRule(e.ctx, store.DeleteAvailabilityRuleParams{ID: rule.ID, ProviderID: e.p.Provider.ID}); err != nil {
		t.Fatal(err)
	}

	slot := e.slotAt(svc, dhaka(3, 3, 10, 0))
	var wg sync.WaitGroup
	var bookErr error
	var res schedule.Result
	wg.Go(func() { _, bookErr = e.book(slot) })
	wg.Go(func() { res, _ = e.gen.SyncService(e.ctx, e.p.Provider.ID, svc.ID, booking.System) })
	wg.Wait()

	got := e.p.GetSlot(t, slot.ID)
	switch {
	case bookErr == nil:
		if got.Status != "open" || got.BookedCount != 1 {
			t.Errorf("booking won but slot is %s/%d", got.Status, got.BookedCount)
		}
	case errors.Is(bookErr, booking.ErrSlotUnavailable):
		if got.Status != "closed" || res.Closed == 0 {
			t.Errorf("sync won but slot is %s (%+v)", got.Status, res)
		}
	default:
		t.Errorf("booking: %v", bookErr)
	}
}

func TestSyncAllAndWorker(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(3)
	other := bookingtest.NewProvider(t, e.db)
	yoga := other.Service(t, bookingtest.Ticket("Yoga", time.Hour))
	if _, err := other.Q.CreateAvailabilityRule(e.ctx, store.CreateAvailabilityRuleParams{
		ProviderID: other.Provider.ID, ServiceID: yoga.ID, Weekday: int16(time.Tuesday), StartMinute: 7 * 60, EndMinute: 8 * 60,
	}); err != nil {
		t.Fatal(err)
	}

	w := schedule.NewRollForwardWorker(e.gen, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err := w.Work(e.ctx, nil); err != nil {
		t.Fatal(err)
	}
	if n := e.count(`SELECT count(*) FROM slots WHERE service_id = $1`, svc.ID); n == 0 {
		t.Error("first provider has no slots")
	}
	if n := e.count(`SELECT count(*) FROM slots WHERE service_id = $1`, yoga.ID); n == 0 {
		t.Error("second provider has no slots")
	}
}

func TestDailyAt(t *testing.T) {
	s := schedule.DailyAt(0, 15)
	for now, want := range map[time.Time]time.Time{
		time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC):    time.Date(2026, 3, 2, 0, 15, 0, 0, time.UTC),
		time.Date(2026, 3, 2, 0, 15, 0, 0, time.UTC):   time.Date(2026, 3, 3, 0, 15, 0, 0, time.UTC),
		time.Date(2026, 12, 31, 23, 0, 0, 0, time.UTC): time.Date(2027, 1, 1, 0, 15, 0, 0, time.UTC),
	} {
		if got := s.Next(now); !got.Equal(want) {
			t.Errorf("Next(%v) = %v, want %v", now, got, want)
		}
	}
}

// Each person gets their own times: the shared hours, or their own hours
// instead, and nothing for someone who doesn't do the service.
func TestSyncPeople(t *testing.T) {
	e := newEnv(t)
	rahim, sumon := e.p.Person(t, "Rahim"), e.p.Person(t, "Sumon")
	p := bookingtest.Appointment("Haircut", 30*time.Minute)
	p.MaxAdvanceDays = 6
	svc := e.p.Service(t, p)
	e.p.Link(t, svc, rahim)
	e.rule(svc, time.Tuesday, 10*60, 11*60) // 10:00, 10:30
	if _, err := e.p.Q.CreateAvailabilityRule(e.ctx, store.CreateAvailabilityRuleParams{
		ProviderID: e.p.Provider.ID, ServiceID: svc.ID, Weekday: int16(time.Friday),
		StartMinute: 15 * 60, EndMinute: 16 * 60, ResourceID: &rahim.ID, // only Rahim: 15:00, 15:30
	}); err != nil {
		t.Fatal(err)
	}
	open := func(r store.Resource) int {
		return e.count(`SELECT count(*) FROM slots WHERE service_id = $1 AND resource_id = $2 AND status = 'open'`, svc.ID, r.ID)
	}
	if res := e.sync(svc); res.Created != 4 {
		t.Fatalf("first sync: %+v", res)
	}
	if a, b, c := open(e.p.Resource), open(rahim), open(sumon); a != 2 || b != 2 || c != 0 {
		t.Errorf("times: %d, %d, %d", a, b, c)
	}
	if res := e.sync(svc); res.Created+res.Closed+res.Updated+res.Reopened != 0 {
		t.Errorf("second sync changed things: %+v", res)
	}

	// Rahim stops: his empty times close, a booked one is reported.
	slot := e.slotAt(svc, dhaka(3, 6, 15, 0))
	if _, err := e.book(slot); err != nil {
		t.Fatal(err)
	}
	if _, err := e.p.Q.UnlinkServiceResource(e.ctx, store.UnlinkServiceResourceParams{ProviderID: e.p.Provider.ID, ServiceID: svc.ID, ResourceID: rahim.ID}); err != nil {
		t.Fatal(err)
	}
	if res := e.sync(svc); res.Closed != 1 || len(res.Conflicts) != 1 || res.Conflicts[0].SlotID != slot.ID {
		t.Errorf("after Rahim stops: %+v", res)
	}
	if _, err := e.gen.AddSlot(e.ctx, e.p.Provider.ID, svc.ID, rahim.ID, dhaka(3, 7, 9, 0), booking.Provider); !errors.Is(err, schedule.ErrNotDoingService) {
		t.Errorf("one-off for Rahim: %v", err)
	}
}

func TestConflicts(t *testing.T) {
	e := newEnv(t)
	svc := e.barber(7)
	e.sync(svc)
	keep, lose := e.slotAt(svc, dhaka(3, 4, 10, 0)), e.slotAt(svc, dhaka(3, 5, 10, 0))
	for _, s := range []store.Slot{keep, lose} {
		if _, err := e.book(s); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := e.gen.Conflicts(e.ctx, e.p.Provider.ID); err != nil || len(got) != 0 {
		t.Fatalf("before: %v, %v", got, err)
	}
	if _, err := e.db.Exec(e.ctx, `DELETE FROM availability_rules WHERE weekday = 4`); err != nil { // Thursday
		t.Fatal(err)
	}
	got, err := e.gen.Conflicts(e.ctx, e.p.Provider.ID)
	if err != nil || len(got) != 1 || got[0] != lose.ID {
		t.Fatalf("after: %v, %v; want slot %d", got, err, lose.ID)
	}
}
