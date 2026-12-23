package booking

import (
	"context"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/store"
)

// Busy blocks are written only by this package. The *Tx helpers are
// exported so the slot generator (internal/schedule) can create and close
// slots inside its own transaction, under the same lock order as bookings.

// LockResourceTx takes the resource row lock: always the first lock in any
// transaction that changes slots, bookings or busy blocks (PLAN.md §6).
func LockResourceTx(ctx context.Context, q *store.Queries, providerID, resourceID int64) error {
	_, err := q.LockResource(ctx, store.LockResourceParams{ID: resourceID, ProviderID: providerID})
	return notFound(err)
}

// ReserveSlotTx gives a slot its busy block, [start, busy_until), unless it
// already has one. It returns ErrTimeTaken when the resource is busy at
// that time; the insert runs in a savepoint, so tx stays usable either way.
// The caller must hold the resource lock.
func ReserveSlotTx(ctx context.Context, tx pgx.Tx, s store.Slot) error {
	q := store.New(tx)
	has, err := q.SlotHasBusyBlock(ctx, store.SlotHasBusyBlockParams{SlotID: s.ID, ProviderID: s.ProviderID})
	if err != nil || has {
		return err
	}
	sp, err := tx.Begin(ctx)
	if err != nil {
		return err
	}
	err = store.New(sp).InsertSlotBusyBlock(ctx, store.InsertSlotBusyBlockParams{
		ProviderID: s.ProviderID,
		ResourceID: s.ResourceID,
		StartTime:  s.StartTime,
		EndTime:    s.BusyUntil,
		SlotID:     s.ID,
	})
	if err != nil {
		_ = sp.Rollback(ctx)
		if isExclusion(err) {
			return ErrTimeTaken
		}
		return err
	}
	return sp.Commit(ctx)
}

// ReleaseSlotTx removes a slot's busy block, if it has one. The caller must
// hold the resource lock and must only release a slot with no active
// bookings.
func ReleaseSlotTx(ctx context.Context, q *store.Queries, providerID, slotID int64) error {
	_, err := q.DeleteSlotBusyBlock(ctx, store.DeleteSlotBusyBlockParams{SlotID: slotID, ProviderID: providerID})
	return err
}

// releaseIfUnused frees the slot's time once nobody is booked, unless the
// slot reserves its time anyway (classes and events).
func releaseIfUnused(ctx context.Context, q *store.Queries, s store.Slot, bookedNow int32) error {
	if bookedNow > 0 || (s.ReservesTime && s.Status == "open") {
		return nil
	}
	return ReleaseSlotTx(ctx, q, s.ProviderID, s.ID)
}

// ReserveSlotsTx gives many slots their busy blocks in one statement and
// returns how many could not get one, because the resource is busy then or
// two of the slots overlap (the earlier one wins). The caller must hold the
// resource locks, and none of the slots may have a block yet.
func ReserveSlotsTx(ctx context.Context, q *store.Queries, providerID int64, slotIDs []int64) (blocked int, err error) {
	if len(slotIDs) == 0 {
		return 0, nil
	}
	n, err := q.InsertSlotBusyBlocks(ctx, store.InsertSlotBusyBlocksParams{ProviderID: providerID, Ids: slotIDs})
	return len(slotIDs) - int(n), err
}

// ReleaseSlotsTx is ReleaseSlotTx for many slots.
func ReleaseSlotsTx(ctx context.Context, q *store.Queries, providerID int64, slotIDs []int64) error {
	return q.DeleteSlotBusyBlocks(ctx, store.DeleteSlotBusyBlocksParams{ProviderID: providerID, Ids: slotIDs})
}

// TimeOffInput blocks [Start, End) for people or places (holiday, break,
// repairs).
type TimeOffInput struct {
	ProviderID  int64
	ResourceIDs []int64
	Start, End  time.Time
	Note        string // only the business sees it
	Actor       Actor
}

// TimeOffConflictError lists the bookings in the way of time off. They are
// never cancelled automatically. errors.Is(err, ErrTimeTaken) is true. With
// no bookings, the clash is with other time off.
type TimeOffConflictError struct{ Bookings []Booking }

func (e *TimeOffConflictError) Error() string {
	return "booking: time off clashes with bookings or other time off"
}
func (e *TimeOffConflictError) Is(target error) bool { return target == ErrTimeTaken }

// AddTimeOff blocks time for all the given people or places, or for none of
// them when a booking is in the way. Sessions nobody has booked give way.
func (e *Engine) AddTimeOff(ctx context.Context, in TimeOffInput) error {
	if !in.End.After(in.Start) {
		return &InputError{Field: "end", Problem: "must be after start"}
	}
	if len(in.ResourceIDs) == 0 {
		return ErrNotFound
	}
	ids := slices.Compact(slices.Sorted(slices.Values(in.ResourceIDs)))
	start, end := in.Start.UTC(), in.End.UTC()
	return e.inTx(ctx, func(tx pgx.Tx, q *store.Queries) error {
		for _, id := range ids {
			if err := LockResourceTx(ctx, q, in.ProviderID, id); err != nil {
				return err
			}
		}
		booked, err := q.ListBookedSlotsIn(ctx, store.ListBookedSlotsInParams{
			ProviderID: in.ProviderID, ResourceIds: ids, StartTime: start, EndTime: end,
		})
		if err != nil {
			return err
		}
		if len(booked) > 0 {
			list, err := bookingsInSlots(ctx, q, in.ProviderID, booked)
			if err != nil {
				return err
			}
			return &TimeOffConflictError{Bookings: list}
		}
		if err := q.ReleaseEmptyBlocksIn(ctx, store.ReleaseEmptyBlocksInParams{
			ProviderID: in.ProviderID, ResourceIds: ids, StartTime: start, EndTime: end,
		}); err != nil {
			return err
		}
		for _, id := range ids {
			block, err := q.InsertTimeOff(ctx, store.InsertTimeOffParams{
				ProviderID: in.ProviderID, ResourceID: id, StartTime: start, EndTime: end, Note: cleanReason(in.Note),
			})
			if isExclusion(err) {
				return &TimeOffConflictError{}
			}
			if err != nil {
				return err
			}
			if err := audit(ctx, q, in.ProviderID, in.Actor, "time_off.create", "busy_block", block, nil,
				map[string]any{"resource_id": id, "start": start, "end": end}); err != nil {
				return err
			}
		}
		return nil
	})
}

// RemoveTimeOff opens the time again. Sessions that had given way hold
// their time again.
func (e *Engine) RemoveTimeOff(ctx context.Context, providerID, id int64, by Actor) error {
	return e.inTx(ctx, func(_ pgx.Tx, q *store.Queries) error {
		off, err := q.GetTimeOff(ctx, store.GetTimeOffParams{ID: id, ProviderID: providerID})
		if err != nil {
			return notFound(err)
		}
		if err := LockResourceTx(ctx, q, providerID, off.ResourceID); err != nil {
			return err
		}
		n, err := q.DeleteTimeOff(ctx, store.DeleteTimeOffParams{ID: id, ProviderID: providerID})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrNotFound
		}
		sessions, err := q.ListUnblockedSessionsIn(ctx, store.ListUnblockedSessionsInParams{
			ProviderID: providerID, ResourceID: off.ResourceID, Now: e.clock.Now(), StartTime: off.StartTime, EndTime: off.EndTime,
		})
		if err != nil {
			return err
		}
		if _, err := ReserveSlotsTx(ctx, q, providerID, sessions); err != nil {
			return err
		}
		return audit(ctx, q, providerID, by, "time_off.delete", "busy_block", id,
			map[string]any{"resource_id": off.ResourceID, "start": off.StartTime, "end": off.EndTime}, nil)
	})
}

// BookingsInSlots returns the confirmed bookings of these slots, by time.
func (e *Engine) BookingsInSlots(ctx context.Context, providerID int64, slotIDs []int64) ([]Booking, error) {
	return bookingsInSlots(ctx, store.New(e.db), providerID, slotIDs)
}

func bookingsInSlots(ctx context.Context, q *store.Queries, providerID int64, slotIDs []int64) ([]Booking, error) {
	if len(slotIDs) == 0 {
		return nil, nil
	}
	rows, err := q.ListConfirmedInSlots(ctx, store.ListConfirmedInSlotsParams{ProviderID: providerID, SlotIds: slotIDs})
	if err != nil {
		return nil, err
	}
	out := make([]Booking, 0, len(rows))
	for _, r := range rows {
		out = append(out, bookingFromRow(store.GetBookingDetailRow(r)))
	}
	return out, nil
}
