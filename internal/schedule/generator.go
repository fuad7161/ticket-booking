package schedule

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/booking"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/store"
)

var (
	ErrNotFound        = errors.New("schedule: not found")
	ErrSlotExists      = errors.New("schedule: this service already has a time at that start")
	ErrInPast          = errors.New("schedule: that time has already passed")
	ErrTooFar          = errors.New("schedule: that date is too far ahead")
	ErrServiceArchived = errors.New("schedule: the service is archived")
	ErrSwitchedOff     = errors.New("schedule: this service is switched off on that day")
	ErrNotDoingService = errors.New("schedule: this person or place doesn't do that service")
)

// Generator turns availability rules into slots. Slot rows are created and
// closed here; busy blocks are written through the booking package's *Tx
// helpers, under the same resource lock as bookings.
type Generator struct {
	db    *pgxpool.Pool
	clock clock.Clock
}

// NewGenerator returns a Generator.
func NewGenerator(db *pgxpool.Pool, clk clock.Clock) *Generator {
	return &Generator{db: db, clock: clk}
}

// Result says what a sync changed.
type Result struct {
	Created  int // new slots
	Reopened int // empty slots offered again
	Updated  int // empty slots changed to the current service settings
	Closed   int // empty slots no longer offered
	// Blocked counts slots of services that reserve time whose time is
	// already busy (time off, another class). They stay unbookable until
	// that time is freed; the next sync tries again.
	Blocked int
	// Conflicts are booked slots the rules no longer offer. They are never
	// changed automatically; the provider resolves them (M4).
	Conflicts []Conflict
}

// Conflict is a booked slot outside the current open hours.
type Conflict struct {
	SlotID int64
	Start  time.Time
	Booked int
}

func (r Result) changed() bool {
	return r.Created+r.Reopened+r.Updated+r.Closed > 0
}

// SyncService makes the service's future rule-made slots match its hours,
// switches and settings, from now to max_advance_days ahead (+1 day of
// margin). It is idempotent: a second run changes nothing. Only empty slots
// are created or changed (PLAN.md §6 rule 9). What is switched off is closed,
// also with bookings in it: they stay, and nobody else can book.
func (g *Generator) SyncService(ctx context.Context, providerID, serviceID int64, by booking.Actor) (Result, error) {
	var res Result
	err := g.locked(ctx, providerID, func(q *store.Queries) error {
		// Read the settings only now: another run may have been applying
		// newer ones while this one waited for the locks.
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: serviceID, ProviderID: providerID})
		if err != nil {
			return notFound(err)
		}
		plan, err := g.untilHorizon(ctx, q, svc)
		if err != nil {
			return err
		}
		// Later slots too: the service may have been open for longer.
		res, err = g.sync(ctx, q, plan, svc, g.clock.Now().AddDate(20, 0, 0), by, nil)
		return err
	})
	return res, err
}

// locked runs f in a transaction that holds every person and place of a
// business, in ID order. Everyone, because someone who no longer does a
// service may still have times to close.
func (g *Generator) locked(ctx context.Context, providerID int64, f func(*store.Queries) error) error {
	return pgx.BeginTxFunc(ctx, g.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := store.New(tx)
		all, err := q.ListResources(ctx, providerID)
		if err != nil {
			return err
		}
		for _, r := range all {
			if err := booking.LockResourceTx(ctx, q, providerID, r.ID); err != nil {
				return err
			}
		}
		return f(q)
	})
}

// untilHorizon is the plan from today to the last date the service gets
// times for.
func (g *Generator) untilHorizon(ctx context.Context, q *store.Queries, svc store.Service) (*Plan, error) {
	provider, err := q.GetProvider(ctx, svc.ProviderID)
	if err != nil {
		return nil, notFound(err)
	}
	loc, err := time.LoadLocation(provider.Timezone)
	if err != nil {
		return nil, fmt.Errorf("provider %d timezone %q: %w", provider.ID, provider.Timezone, err)
	}
	today := DateOf(g.clock.Now().In(loc))
	return loadPlan(ctx, q, svc.ProviderID, today, today.AddDays(int(svc.MaxAdvanceDays)+1))
}

// sync makes the slots of one service that start before a time match the
// plan, from the plan's first date. reopen says which closed slots were just
// switched on: slots with bookings, and one-time sessions, are opened only
// then, because they can be closed for other reasons too (CancelDay). The
// caller holds the resource locks.
func (g *Generator) sync(ctx context.Context, q *store.Queries, plan *Plan, svc store.Service, before time.Time, by booking.Actor, reopen func(store.Slot) bool) (Result, error) {
	var res Result
	providerID, serviceID, now := svc.ProviderID, svc.ID, g.clock.Now()
	after := now
	if first := plan.midnight(plan.first).Add(-time.Microsecond); first.After(after) {
		after = first
	}
	want := plan.offers(svc, now)
	existing, err := q.LockFutureSlots(ctx, store.LockFutureSlotsParams{ProviderID: providerID, ServiceID: serviceID, After: after, Before: before})
	if err != nil {
		return res, err
	}
	// Decide first, then write in bulk: a service can have thousands of
	// slots, and the database may be a long round trip away.
	var closeIDs, refreshIDs, reserveIDs, shutIDs, openIDs []int64
	for _, row := range existing {
		s := row.Slot
		key := slotKey{s.ResourceID, s.StartTime.Unix()}
		offer, offered := want[key]
		delete(want, key) // handled: never insert a second slot at this time
		wanted := offered && offer.on
		if s.Status == "cancelled" {
			continue // by the provider (sick day): never brought back
		}
		if s.BookedCount > 0 || s.Origin != "rule" {
			if s.Origin == "rule" && !offered && !plan.beyond(svc, s.StartTime, now) {
				res.Conflicts = append(res.Conflicts, Conflict{SlotID: s.ID, Start: s.StartTime, Booked: int(s.BookedCount)})
			}
			switch off := plan.offAt(s); {
			case off && s.Status == "open":
				shutIDs = append(shutIDs, s.ID)
				if s.BookedCount == 0 {
					closeIDs = append(closeIDs, s.ID) // frees the time it held
				}
				res.Closed++
			case !off && s.Status == "closed" && reopen != nil && reopen(s):
				openIDs = append(openIDs, s.ID)
				if s.ReservesTime && !row.HasBlock {
					reserveIDs = append(reserveIDs, s.ID)
				}
				res.Reopened++
			}
			continue
		}
		switch {
		case wanted && s.Status == "open" && matches(s, svc):
			if s.ReservesTime && !row.HasBlock {
				reserveIDs = append(reserveIDs, s.ID) // its time may have been freed since
			}
		case wanted:
			refreshIDs = append(refreshIDs, s.ID)
			if s.Status == "open" {
				res.Updated++
			} else {
				res.Reopened++
			}
		case s.Status == "open":
			closeIDs = append(closeIDs, s.ID)
			res.Closed++
		}
	}
	for k, o := range want {
		if !o.on {
			delete(want, k)
		}
	}

	if ids := slices.Concat(closeIDs, refreshIDs); len(ids) > 0 {
		if err := booking.ReleaseSlotsTx(ctx, q, providerID, ids); err != nil {
			return res, err
		}
	}
	if len(closeIDs) > 0 {
		if err := q.CloseEmptySlots(ctx, store.CloseEmptySlotsParams{ProviderID: providerID, Ids: closeIDs}); err != nil {
			return res, err
		}
	}
	for status, ids := range map[string][]int64{"closed": shutIDs, "open": openIDs} {
		if len(ids) > 0 {
			if err := q.SetSlotsStatus(ctx, store.SetSlotsStatusParams{ProviderID: providerID, Ids: ids, Status: status}); err != nil {
				return res, err
			}
		}
	}
	if len(refreshIDs) > 0 {
		if err := q.RefreshEmptySlots(ctx, store.RefreshEmptySlotsParams{
			ProviderID: providerID, Ids: refreshIDs, DurationMinutes: svc.DurationMinutes,
			BusyMinutes: svc.DurationMinutes + svc.BufferAfterMinutes, Capacity: svc.Capacity, ReservesTime: svc.ReservesTime,
		}); err != nil {
			return res, err
		}
	}
	var created []int64
	if len(want) > 0 {
		p := store.InsertRuleSlotsParams{
			ProviderID: providerID, ServiceID: serviceID, Capacity: svc.Capacity, ReservesTime: svc.ReservesTime,
		}
		for _, k := range sortedKeys(want) {
			sp := slotParams(svc, k.resource, want[k].start, "rule")
			p.ResourceIds = append(p.ResourceIds, sp.ResourceID)
			p.Starts = append(p.Starts, sp.StartTime)
			p.Ends = append(p.Ends, sp.EndTime)
			p.BusyUntils = append(p.BusyUntils, sp.BusyUntil)
		}
		if created, err = q.InsertRuleSlots(ctx, p); err != nil {
			return res, err
		}
		res.Created = len(created)
	}
	if svc.ReservesTime {
		reserveIDs = slices.Concat(reserveIDs, refreshIDs, created)
	}
	if len(reserveIDs) > 0 {
		if res.Blocked, err = booking.ReserveSlotsTx(ctx, q, providerID, reserveIDs); err != nil {
			return res, err
		}
	}

	if !res.changed() && len(res.Conflicts) == 0 {
		return res, nil
	}
	return res, booking.AuditTx(ctx, q, providerID, by, "slots.sync", "service", serviceID, nil, map[string]int{
		"created": res.Created, "reopened": res.Reopened, "updated": res.Updated,
		"closed": res.Closed, "blocked": res.Blocked, "conflicts": len(res.Conflicts),
	})
}

// beyond reports a booking further ahead than the service is open for: made
// when it was open for longer. The hours decide once its day comes near.
func (p *Plan) beyond(svc store.Service, start, now time.Time) bool {
	return svc.ArchivedAt == nil && p.horizon(svc, now).Before(DateOf(start.In(p.Loc)))
}

// matches reports whether an empty slot already has the service's settings.
func matches(s store.Slot, svc store.Service) bool {
	p := slotParams(svc, s.ResourceID, s.StartTime, s.Origin)
	return s.EndTime.Equal(p.EndTime) && s.BusyUntil.Equal(p.BusyUntil) &&
		s.Capacity == p.Capacity && s.ReservesTime == p.ReservesTime
}

// Conflicts returns the booked future times of active services that the
// current hours no longer offer, so the owner can call those customers. A
// switch for one day only stops new bookings, so it makes no conflict. It
// changes nothing.
func (g *Generator) Conflicts(ctx context.Context, providerID int64) ([]int64, error) {
	q := store.New(g.db)
	now := g.clock.Now()
	booked, err := q.ListBookedRuleSlots(ctx, store.ListBookedRuleSlotsParams{ProviderID: providerID, After: now})
	if err != nil || len(booked) == 0 {
		return nil, err
	}
	services, err := q.ListActiveServices(ctx, providerID)
	if err != nil || len(services) == 0 {
		return nil, err
	}
	longest := slices.MaxFunc(services, func(a, b store.Service) int { return cmp.Compare(a.MaxAdvanceDays, b.MaxAdvanceDays) })
	plan, err := g.untilHorizon(ctx, q, longest)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, svc := range services {
		var want map[slotKey]offer
		for _, b := range booked {
			if b.ServiceID != svc.ID || plan.beyond(svc, b.StartTime, now) {
				continue
			}
			if want == nil {
				want = plan.offers(svc, now)
			}
			if _, ok := want[slotKey{b.ResourceID, b.StartTime.Unix()}]; !ok {
				out = append(out, b.ID)
			}
		}
	}
	return out, nil
}

// AddSlot adds a one-off time for a service (a workshop, an extra session)
// with one of the people or places that do it.
// For a service that reserves time it returns booking.ErrTimeTaken when the
// provider is already busy then.
func (g *Generator) AddSlot(ctx context.Context, providerID, serviceID, resourceID int64, start time.Time, by booking.Actor) (store.Slot, error) {
	var slot store.Slot
	err := pgx.BeginTxFunc(ctx, g.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		q := store.New(tx)
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: serviceID, ProviderID: providerID})
		if err != nil {
			return notFound(err)
		}
		if svc.ArchivedAt != nil {
			return ErrServiceArchived
		}
		if !start.After(g.clock.Now()) {
			return ErrInPast
		}
		if err := booking.LockResourceTx(ctx, q, providerID, resourceID); err != nil {
			if errors.Is(err, booking.ErrNotFound) {
				return ErrNotFound
			}
			return err
		}
		does, err := q.ResourceDoesService(ctx, store.ResourceDoesServiceParams{
			ProviderID: providerID, ServiceID: serviceID, ResourceID: resourceID,
		})
		if err != nil {
			return err
		}
		if !does {
			return ErrNotDoingService
		}
		// The next sync would close it again.
		plan, err := g.dayPlan(ctx, q, providerID, start)
		if err != nil {
			return err
		}
		if plan.offAt(store.Slot{ServiceID: serviceID, ResourceID: resourceID, StartTime: start}) {
			return ErrSwitchedOff
		}
		slot, err = q.InsertSlot(ctx, slotParams(svc, resourceID, start, "manual"))
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrSlotExists
		}
		if err != nil {
			return err
		}
		if svc.ReservesTime {
			if err := booking.ReserveSlotTx(ctx, tx, slot); err != nil {
				return err
			}
		}
		return booking.AuditTx(ctx, q, providerID, by, "slot.create", "slot", slot.ID, nil,
			map[string]any{"service_id": serviceID, "resource_id": resourceID, "start": slot.StartTime, "origin": "manual"})
	})
	return slot, err
}

// SyncAll rolls every active service of every active provider forward
// (the daily job). One failing service doesn't stop the others.
func (g *Generator) SyncAll(ctx context.Context, log *slog.Logger) error {
	q := store.New(g.db)
	providers, err := q.ListActiveProviderIDs(ctx)
	if err != nil {
		return err
	}
	var errs []error
	for _, pid := range providers {
		services, err := q.ListActiveServices(ctx, pid)
		if err != nil {
			errs = append(errs, fmt.Errorf("provider %d: %w", pid, err))
			continue
		}
		for _, svc := range services {
			res, err := g.SyncService(ctx, pid, svc.ID, booking.System)
			if err != nil {
				errs = append(errs, fmt.Errorf("provider %d service %d: %w", pid, svc.ID, err))
				continue
			}
			if res.changed() || len(res.Conflicts) > 0 || res.Blocked > 0 {
				log.InfoContext(ctx, "slots synced", "provider_id", pid, "service_id", svc.ID,
					"created", res.Created, "reopened", res.Reopened, "updated", res.Updated,
					"closed", res.Closed, "blocked", res.Blocked, "conflicts", len(res.Conflicts))
			}
		}
	}
	return errors.Join(errs...)
}

func slotParams(svc store.Service, resourceID int64, start time.Time, origin string) store.InsertSlotParams {
	start = start.UTC()
	end := start.Add(minutes(svc.DurationMinutes))
	return store.InsertSlotParams{
		ProviderID:   svc.ProviderID,
		ServiceID:    svc.ID,
		ResourceID:   resourceID,
		StartTime:    start,
		EndTime:      end,
		BusyUntil:    end.Add(minutes(svc.BufferAfterMinutes)),
		Capacity:     svc.Capacity,
		ReservesTime: svc.ReservesTime,
		Origin:       origin,
	}
}

// rulesFor returns the hours of one person or place: their own if they have
// any, otherwise the shared ones.
func rulesFor(rows []store.AvailabilityRule, resourceID int64) []Rule {
	own := slices.ContainsFunc(rows, func(r store.AvailabilityRule) bool {
		return r.ResourceID != nil && *r.ResourceID == resourceID
	})
	out := make([]Rule, 0, len(rows))
	for _, r := range rows {
		if own != (r.ResourceID != nil) || (own && *r.ResourceID != resourceID) {
			continue
		}
		rule := Rule{Weekday: time.Weekday(r.Weekday), Start: int(r.StartMinute), End: int(r.EndMinute)}
		if r.IntervalMinutes != nil {
			rule.Every = int(*r.IntervalMinutes)
		}
		if r.ValidFrom != nil {
			d := DateOf(*r.ValidFrom)
			rule.From = &d
		}
		if r.ValidUntil != nil {
			d := DateOf(*r.ValidUntil)
			rule.Until = &d
		}
		out = append(out, rule)
	}
	return out
}

// slotKey is one start time of one person or place.
type slotKey struct{ resource, start int64 } // start in unix seconds

func sortedKeys(m map[slotKey]offer) []slotKey {
	return slices.SortedFunc(maps.Keys(m), func(a, b slotKey) int {
		return cmp.Or(cmp.Compare(a.start, b.start), cmp.Compare(a.resource, b.resource))
	})
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func minutes(n int32) time.Duration { return time.Duration(n) * time.Minute }
