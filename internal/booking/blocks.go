package booking

import (
	"context"
	"errors"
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

// AddTimeOff blocks [start, end) on the provider's resource (holiday,
// break). It returns ErrTimeTaken if anything is already booked or reserved
// in that time. (The editor that lists the conflicts comes in M4.)
func (e *Engine) AddTimeOff(ctx context.Context, providerID int64, start, end time.Time, note string, by Actor) (int64, error) {
	if !end.After(start) {
		return 0, &InputError{Field: "end", Problem: "must be after start"}
	}
	var id int64
	err := e.inTx(ctx, func(tx pgx.Tx, q *store.Queries) error {
		res, err := q.GetDefaultResource(ctx, providerID)
		if err != nil {
			return notFound(err)
		}
		if err := LockResourceTx(ctx, q, providerID, res.ID); err != nil {
			return err
		}
		sp, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		id, err = store.New(sp).InsertTimeOff(ctx, store.InsertTimeOffParams{
			ProviderID: providerID, ResourceID: res.ID, StartTime: start.UTC(), EndTime: end.UTC(), Note: note,
		})
		if err != nil {
			_ = sp.Rollback(ctx)
			if isExclusion(err) {
				return ErrTimeTaken
			}
			return err
		}
		if err := sp.Commit(ctx); err != nil {
			return err
		}
		return audit(ctx, q, providerID, by, "time_off.create", "busy_block", id, nil,
			map[string]any{"start": start.UTC(), "end": end.UTC()})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		err = ErrNotFound
	}
	return id, err
}
