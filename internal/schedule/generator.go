package schedule

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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
		provider, err := q.GetProvider(ctx, providerID)
		if err != nil {
			return notFound(err)
		}
		loc, err := time.LoadLocation(provider.Timezone)
		if err != nil {
			return fmt.Errorf("provider %d timezone %q: %w", providerID, provider.Timezone, err)
		}
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: serviceID, ProviderID: providerID})
		if err != nil {
			return notFound(err)
		}
		resource, err := q.GetDefaultResource(ctx, providerID)
		if err != nil {
			return notFound(err)
		}
		if err := booking.LockResourceTx(ctx, q, providerID, resource.ID); err != nil {
			return err
		}

		now := g.clock.Now()
		want := map[int64]time.Time{} // unix seconds → start
		if svc.ArchivedAt == nil && provider.ArchivedAt == nil {
			rows, err := q.ListServiceRules(ctx, store.ListServiceRulesParams{ProviderID: providerID, ServiceID: serviceID})
			if err != nil {
				return err
			}
			today := DateOf(now.In(loc))
			for _, s := range Starts(rulesFrom(rows), loc, minutes(svc.DurationMinutes), today, today.AddDays(int(svc.MaxAdvanceDays)+1)) {
				if s.After(now) {
					want[s.Unix()] = s
				}
			}
		}

		existing, err := q.LockFutureRuleSlots(ctx, store.LockFutureRuleSlotsParams{ProviderID: providerID, ServiceID: serviceID, After: now})
		if err != nil {
			return err
		}
		for _, row := range existing {
			s := row.Slot
			_, wanted := want[s.StartTime.Unix()]
			delete(want, s.StartTime.Unix()) // handled: never insert a second slot at this time
			switch {
			case s.Status == "cancelled":
				// Cancelled by the provider (sick day): never brought back.
			case s.BookedCount > 0:
				if !wanted {
					res.Conflicts = append(res.Conflicts, Conflict{SlotID: s.ID, Start: s.StartTime, Booked: int(s.BookedCount)})
				}
			case wanted:
				if err := g.refresh(ctx, tx, q, &res, svc, s, row.HasBlock); err != nil {
					return err
				}
			case s.Status == "open":
				if err := booking.ReleaseSlotTx(ctx, q, providerID, s.ID); err != nil {
					return err
				}
				if err := q.SetSlotStatus(ctx, store.SetSlotStatusParams{Status: "closed", ID: s.ID, ProviderID: providerID}); err != nil {
					return err
				}
				res.Closed++
			}
		}

		for _, start := range sortedTimes(want) {
			slot, err := q.InsertSlot(ctx, slotParams(svc, resource.ID, start, "rule"))
			if errors.Is(err, pgx.ErrNoRows) {
				continue // a manual or past slot already holds this start time
			}
			if err != nil {
				return err
			}
			res.Created++
			if err := reserve(ctx, tx, &res, slot); err != nil {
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

// refresh makes an empty, wanted slot match the current service settings
// and opens it.
func (g *Generator) refresh(ctx context.Context, tx pgx.Tx, q *store.Queries, res *Result, svc store.Service, s store.Slot, hasBlock bool) error {
	p := slotParams(svc, s.ResourceID, s.StartTime, "rule")
	same := s.EndTime.Equal(p.EndTime) && s.BusyUntil.Equal(p.BusyUntil) &&
		s.Capacity == p.Capacity && s.ReservesTime == p.ReservesTime
	if s.Status == "open" && same {
		if s.ReservesTime && !hasBlock {
			return reserve(ctx, tx, res, s) // its time may have been freed since
		}
		return nil
	}
	if hasBlock {
		if err := booking.ReleaseSlotTx(ctx, q, s.ProviderID, s.ID); err != nil {
			return err
		}
	}
	if err := q.RefreshEmptySlot(ctx, store.RefreshEmptySlotParams{
		EndTime: p.EndTime, BusyUntil: p.BusyUntil, Capacity: p.Capacity, ReservesTime: p.ReservesTime,
		ID: s.ID, ProviderID: s.ProviderID,
	}); err != nil {
		return err
	}
	if s.Status == "open" {
		res.Updated++
	} else {
		res.Reopened++
	}
	s.EndTime, s.BusyUntil, s.Capacity, s.ReservesTime, s.Status = p.EndTime, p.BusyUntil, p.Capacity, p.ReservesTime, "open"
	return reserve(ctx, tx, res, s)
}

// reserve gives a slot of a service that reserves time its busy block.
func reserve(ctx context.Context, tx pgx.Tx, res *Result, s store.Slot) error {
	if !s.ReservesTime {
		return nil
	}
	err := booking.ReserveSlotTx(ctx, tx, s)
	if errors.Is(err, booking.ErrTimeTaken) {
		res.Blocked++
		return nil
	}
	return err
}

// AddSlot adds a one-off time for a service (a workshop, an extra session).
// For a service that reserves time it returns booking.ErrTimeTaken when the
// provider is already busy then.
func (g *Generator) AddSlot(ctx context.Context, providerID, serviceID int64, start time.Time, by booking.Actor) (store.Slot, error) {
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
		resource, err := q.GetDefaultResource(ctx, providerID)
		if err != nil {
			return notFound(err)
		}
		if err := booking.LockResourceTx(ctx, q, providerID, resource.ID); err != nil {
			return err
		}
		slot, err = q.InsertSlot(ctx, slotParams(svc, resource.ID, start, "manual"))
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
			map[string]any{"service_id": serviceID, "start": slot.StartTime, "origin": "manual"})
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

func rulesFrom(rows []store.AvailabilityRule) []Rule {
	out := make([]Rule, 0, len(rows))
	for _, r := range rows {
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

func sortedTimes(m map[int64]time.Time) []time.Time {
	out := make([]time.Time, 0, len(m))
	for _, t := range m {
		out = append(out, t)
	}
	slices.SortFunc(out, func(a, b time.Time) int { return a.Compare(b) })
	return out
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func minutes(n int32) time.Duration { return time.Duration(n) * time.Minute }
