package booking

import (
	"context"
	"slices"
	"time"

	"bookingapp/internal/store"
)

// OpenTime is a time a customer can see on the public page.
type OpenTime struct {
	SlotID     int64
	ResourceID int64     // the person or place
	Start, End time.Time // UTC
	Capacity   int
	Left       int // spots left; 0 means full
	Choices    int // set by AnyOf: how many people or places are free then
}

// OpenTimes lists the service's times inside the online booking window, in
// order: one per person or place that does it (see With and AnyOf), leaving out times when the provider is busy with something else.
// Full times are included with Left 0, so a class can be shown as full.
//
// It takes no locks: the answer may be out of date by the time someone
// books, and Create has the final say.
func (e *Engine) OpenTimes(ctx context.Context, svc store.Service) ([]OpenTime, error) {
	return e.openTimes(ctx, svc, nil)
}

// MoveTimes lists the times the booking could move to: other times of the
// same service with enough spots. Times that only clash with the booking's
// own current time are offered, because moving frees it (10:00 → 10:15).
func (e *Engine) MoveTimes(ctx context.Context, svc store.Service, b Booking) ([]OpenTime, error) {
	cur, err := store.New(e.db).GetSlot(ctx, store.GetSlotParams{ID: b.SlotID, ProviderID: b.ProviderID})
	if err != nil {
		return nil, notFound(err)
	}
	var ignore *int64
	if !cur.ReservesTime && int(cur.BookedCount) == b.Quantity {
		ignore = &cur.ID
	}
	times, err := e.openTimes(ctx, svc, ignore)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(times, func(t OpenTime) bool {
		return t.SlotID == b.SlotID || t.Left < b.Quantity
	}), nil
}

func (e *Engine) openTimes(ctx context.Context, svc store.Service, ignoreSlot *int64) ([]OpenTime, error) {
	if svc.ArchivedAt != nil {
		return nil, nil
	}
	now := e.clock.Now()
	rows, err := store.New(e.db).ListOpenSlots(ctx, store.ListOpenSlotsParams{
		ProviderID: svc.ProviderID, ServiceID: svc.ID,
		After: now, Until: now.Add(days(svc.MaxAdvanceDays)), IgnoreSlotID: ignoreSlot,
	})
	if err != nil {
		return nil, err
	}
	out := make([]OpenTime, 0, len(rows))
	for _, r := range rows {
		// The same rule Create applies, so the page never offers a time
		// that is then refused.
		if CheckWindow(now, r.StartTime, minutes(svc.MinNoticeMinutes), days(svc.MaxAdvanceDays)) != nil {
			continue
		}
		out = append(out, OpenTime{
			SlotID: r.ID, ResourceID: r.ResourceID, Start: r.StartTime.UTC(), End: r.EndTime.UTC(),
			Capacity: int(r.Capacity), Left: int(r.Capacity - r.BookedCount),
		})
	}
	return out, nil
}

// ProviderTimes lists the times the provider can book for a customer (phone
// call, walk-in) that start in [from, to): the booking window doesn't apply,
// and a time already under way counts until it ends. With moving set, these
// are the times that booking can move to.
func (e *Engine) ProviderTimes(ctx context.Context, svc store.Service, from, to time.Time, moving *Booking) ([]OpenTime, error) {
	if svc.ArchivedAt != nil {
		return nil, nil
	}
	q := store.New(e.db)
	var ignore *int64
	if moving != nil {
		cur, err := q.GetSlot(ctx, store.GetSlotParams{ID: moving.SlotID, ProviderID: moving.ProviderID})
		if err != nil {
			return nil, notFound(err)
		}
		if !cur.ReservesTime && int(cur.BookedCount) == moving.Quantity {
			ignore = &cur.ID
		}
	}
	rows, err := q.ListOpenSlots(ctx, store.ListOpenSlotsParams{
		ProviderID: svc.ProviderID, ServiceID: svc.ID, IgnoreSlotID: ignore,
		After: from.Add(-time.Microsecond), Until: to.Add(-time.Microsecond), // (after, until] in the query
	})
	if err != nil {
		return nil, err
	}
	now := e.clock.Now()
	out := make([]OpenTime, 0, len(rows))
	for _, r := range rows {
		t := OpenTime{
			SlotID: r.ID, ResourceID: r.ResourceID, Start: r.StartTime.UTC(), End: r.EndTime.UTC(),
			Capacity: int(r.Capacity), Left: int(r.Capacity - r.BookedCount),
		}
		if !now.Before(t.End) || (moving != nil && (t.SlotID == moving.SlotID || t.Left < moving.Quantity)) {
			continue
		}
		out = append(out, t)
	}
	return out, nil
}

// With keeps the times of one person or place.
func With(times []OpenTime, resourceID int64) []OpenTime {
	return slices.DeleteFunc(slices.Clone(times), func(t OpenTime) bool { return t.ResourceID != resourceID })
}

// AnyOf merges times that start together into one, for customers who don't
// mind who they get. A booking stays with one person or place, so the spots
// left are the most that any one of them has.
func AnyOf(times []OpenTime) []OpenTime {
	var out []OpenTime
	for _, t := range times { // ordered by start
		if n := len(out); n > 0 && out[n-1].Start.Equal(t.Start) {
			choices := out[n-1].Choices
			if t.Left > out[n-1].Left {
				out[n-1] = t
			}
			if out[n-1].Choices = choices; t.Left > 0 {
				out[n-1].Choices++
			}
			continue
		}
		if t.Choices = 0; t.Left > 0 {
			t.Choices = 1
		}
		out = append(out, t)
	}
	return out
}

// Nearest returns up to n times with at least quantity spots, the closest
// to target first chosen, in chronological order.
func Nearest(times []OpenTime, target time.Time, quantity, n int) []OpenTime {
	out := slices.DeleteFunc(slices.Clone(times), func(t OpenTime) bool { return t.Left < quantity })
	slices.SortStableFunc(out, func(a, b OpenTime) int {
		return int(a.Start.Sub(target).Abs().Seconds()) - int(b.Start.Sub(target).Abs().Seconds())
	})
	out = out[:min(n, len(out))]
	slices.SortFunc(out, func(a, b OpenTime) int { return a.Start.Compare(b.Start) })
	return out
}

// CustomerCanChange says whether the customer can still cancel or move this
// booking online: nil, or the reason why not (see CheckTransition).
func (e *Engine) CustomerCanChange(b Booking, svc store.Service) error {
	return CheckTransition(b.Status, StatusCancelled, ActorCustomer, e.clock.Now(), b.Start, minutes(svc.CancelCutoffMinutes))
}
