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
	ErrServiceArchived = errors.New("schedule: the service is archived")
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

// SyncService makes the service's future rule-made slots match its rules
// and settings, from now to max_advance_days ahead (+1 day of margin). It is
// idempotent: a second run changes nothing. Only empty slots are created,
// changed or closed (PLAN.md §6 rule 9); manual and cancelled slots are left
// alone.
func (g *Generator) SyncService(ctx context.Context, providerID, serviceID int64, by booking.Actor) (Result, error) {
	var res Result
	err := pgx.BeginTxFunc(ctx, g.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		res = Result{}
		q := store.New(tx)
		// Lock every person and place, in ID order, before reading what
		// they do: someone who no longer does this service may still have
		// times to close.
		all, err := q.ListResources(ctx, providerID)
		if err != nil {
			return err
		}
		for _, r := range all {
			if err := booking.LockResourceTx(ctx, q, providerID, r.ID); err != nil {
				return err
			}
		}
		// Read the settings only now: another run may have been applying
		// newer ones while this one waited for the locks.
		provider, err := q.GetProvider(ctx, providerID)
		if err != nil {
			return notFound(err)
		}
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: serviceID, ProviderID: providerID})
		if err != nil {
			return notFound(err)
		}

		now := g.clock.Now()
		want, err := g.wanted(ctx, q, provider, svc, now)
		if err != nil {
			return err
		}
		existing, err := q.LockFutureRuleSlots(ctx, store.LockFutureRuleSlotsParams{ProviderID: providerID, ServiceID: serviceID, After: now})
		if err != nil {
			return err
		}
		// Decide first, then write in bulk: a service can have thousands of
		// slots, and the database may be a long round trip away.
		var closeIDs, refreshIDs, reserveIDs []int64
		for _, row := range existing {
			s := row.Slot
			key := slotKey{s.ResourceID, s.StartTime.Unix()}
			_, wanted := want[key]
			delete(want, key) // handled: never insert a second slot at this time
			switch {
			case s.Status == "cancelled":
				// Cancelled by the provider (sick day): never brought back.
			case s.BookedCount > 0:
				if !wanted {
					res.Conflicts = append(res.Conflicts, Conflict{SlotID: s.ID, Start: s.StartTime, Booked: int(s.BookedCount)})
				}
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

		if ids := slices.Concat(closeIDs, refreshIDs); len(ids) > 0 {
			if err := booking.ReleaseSlotsTx(ctx, q, providerID, ids); err != nil {
				return err
			}
		}
		if len(closeIDs) > 0 {
			if err := q.CloseEmptySlots(ctx, store.CloseEmptySlotsParams{ProviderID: providerID, Ids: closeIDs}); err != nil {
				return err
			}
		}
		if len(refreshIDs) > 0 {
			if err := q.RefreshEmptySlots(ctx, store.RefreshEmptySlotsParams{
				ProviderID: providerID, Ids: refreshIDs, DurationMinutes: svc.DurationMinutes,
				BusyMinutes: svc.DurationMinutes + svc.BufferAfterMinutes, Capacity: svc.Capacity, ReservesTime: svc.ReservesTime,
			}); err != nil {
				return err
			}
		}
		var created []int64
		if len(want) > 0 {
			p := store.InsertRuleSlotsParams{
				ProviderID: providerID, ServiceID: serviceID, Capacity: svc.Capacity, ReservesTime: svc.ReservesTime,
			}
			for _, k := range sortedKeys(want) {
				sp := slotParams(svc, k.resource, want[k], "rule")
				p.ResourceIds = append(p.ResourceIds, sp.ResourceID)
				p.Starts = append(p.Starts, sp.StartTime)
				p.Ends = append(p.Ends, sp.EndTime)
				p.BusyUntils = append(p.BusyUntils, sp.BusyUntil)
			}
			if created, err = q.InsertRuleSlots(ctx, p); err != nil {
				return err
			}
			res.Created = len(created)
		}
		if svc.ReservesTime {
			reserveIDs = slices.Concat(reserveIDs, refreshIDs, created)
			if res.Blocked, err = booking.ReserveSlotsTx(ctx, q, providerID, reserveIDs); err != nil {
				return err
			}
		}

		if !res.changed() && len(res.Conflicts) == 0 {
			return nil
		}
		return booking.AuditTx(ctx, q, providerID, by, "slots.sync", "service", serviceID, nil, map[string]int{
			"created": res.Created, "reopened": res.Reopened, "updated": res.Updated,
			"closed": res.Closed, "blocked": res.Blocked, "conflicts": len(res.Conflicts),
		})
	})
	return res, err
}

// wanted is every start time the rules offer from now to max_advance_days
// ahead, for everyone who does the service. Archived means none.
func (g *Generator) wanted(ctx context.Context, q *store.Queries, provider store.Provider, svc store.Service, now time.Time) (map[slotKey]time.Time, error) {
	want := map[slotKey]time.Time{}
	if svc.ArchivedAt != nil || provider.ArchivedAt != nil {
		return want, nil
	}
	loc, err := time.LoadLocation(provider.Timezone)
	if err != nil {
		return nil, fmt.Errorf("provider %d timezone %q: %w", provider.ID, provider.Timezone, err)
	}
	rows, err := q.ListServiceRules(ctx, store.ListServiceRulesParams{ProviderID: provider.ID, ServiceID: svc.ID})
	if err != nil {
		return nil, err
	}
	doing, err := q.ListServiceResources(ctx, store.ListServiceResourcesParams{ProviderID: provider.ID, ServiceID: svc.ID})
	if err != nil {
		return nil, err
	}
	today := DateOf(now.In(loc))
	for _, r := range doing {
		for _, s := range Starts(rulesFor(rows, r.ID), loc, minutes(svc.DurationMinutes), today, today.AddDays(int(svc.MaxAdvanceDays)+1)) {
			if s.After(now) {
				want[slotKey{r.ID, s.Unix()}] = s
			}
		}
	}
	return want, nil
}

// matches reports whether an empty slot already has the service's settings.
func matches(s store.Slot, svc store.Service) bool {
	p := slotParams(svc, s.ResourceID, s.StartTime, s.Origin)
	return s.EndTime.Equal(p.EndTime) && s.BusyUntil.Equal(p.BusyUntil) &&
		s.Capacity == p.Capacity && s.ReservesTime == p.ReservesTime
}

// Conflicts returns the booked future times of active services that the
// current hours no longer offer, so the owner can call those customers. It
// changes nothing.
func (g *Generator) Conflicts(ctx context.Context, providerID int64) ([]int64, error) {
	q := store.New(g.db)
	provider, err := q.GetProvider(ctx, providerID)
	if err != nil {
		return nil, notFound(err)
	}
	now := g.clock.Now()
	booked, err := q.ListBookedRuleSlots(ctx, store.ListBookedRuleSlotsParams{ProviderID: providerID, After: now})
	if err != nil || len(booked) == 0 {
		return nil, err
	}
	services, err := q.ListActiveServices(ctx, providerID)
	if err != nil {
		return nil, err
	}
	var out []int64
	for _, svc := range services {
		var want map[slotKey]time.Time
		for _, b := range booked {
			if b.ServiceID != svc.ID {
				continue
			}
			if want == nil {
				if want, err = g.wanted(ctx, q, provider, svc, now); err != nil {
					return nil, err
				}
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

func sortedKeys(m map[slotKey]time.Time) []slotKey {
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
