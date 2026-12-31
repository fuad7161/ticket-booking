package booking

import (
	"bytes"
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/store"
)

// CancelInput cancels one booking.
type CancelInput struct {
	ProviderID int64
	BookingID  int64
	Actor      Actor  // Customer (via the manage link, before the cut-off) or Provider
	Reason     string // optional; shown to the customer when the provider cancels
}

// Cancel cancels a confirmed booking, frees its spots and, when the slot
// becomes empty, frees the provider's time (unless the slot reserves time).
func (e *Engine) Cancel(ctx context.Context, in CancelInput) (Booking, error) {
	reason := cleanReason(in.Reason)
	var out Booking
	err := e.withBooking(ctx, in.ProviderID, in.BookingID, nil, func(tx pgx.Tx, q *store.Queries, l locked) error {
		slot := l.slots[l.booking.SlotID]
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: slot.ServiceID, ProviderID: in.ProviderID})
		if err != nil {
			return err
		}
		now := e.clock.Now()
		if err := CheckTransition(Status(l.booking.Status), StatusCancelled, in.Actor.Kind, now,
			slot.StartTime, minutes(svc.CancelCutoffMinutes)); err != nil {
			return err
		}
		before, err := getBooking(ctx, q, in.ProviderID, in.BookingID)
		if err != nil {
			return err
		}
		if err := cancelLocked(ctx, q, l.booking, in.Actor, reason, now); err != nil {
			return err
		}
		count, err := q.AddBookedCount(ctx, store.AddBookedCountParams{
			Delta: -l.booking.Quantity, ID: slot.ID, ProviderID: in.ProviderID,
		})
		if err != nil {
			return err
		}
		if err := releaseIfUnused(ctx, q, slot, count); err != nil {
			return err
		}
		if out, err = getBooking(ctx, q, in.ProviderID, in.BookingID); err != nil {
			return err
		}
		if err := audit(ctx, q, in.ProviderID, in.Actor, "booking.cancel", "booking", out.ID, auditState(before), auditState(out)); err != nil {
			return err
		}
		if err := notifyOtherSide(ctx, q, out, in.Actor, "cancelled", reason); err != nil {
			return err
		}
		return e.runHooks(ctx, tx, Event{Kind: EventCancelled, Booking: out, Actor: in.Actor})
	})
	return out, err
}

// RescheduleInput moves a booking to another time of the same service.
type RescheduleInput struct {
	ProviderID int64
	BookingID  int64
	NewSlotID  int64
	// AnyResource moves to the new slot's start time with whoever is free.
	// The person or place booked now is kept when they are free then.
	AnyResource bool
	Actor       Actor
}

// Reschedule moves a booking in one transaction. Leaving the old time
// follows the cancel rules (customer cut-off); taking the new time follows
// the Create rules (open, booking window, spots, provider not busy). The
// old time is freed before the new one is reserved, so moving within an
// overlapping range (10:00 → 10:15) works.
func (e *Engine) Reschedule(ctx context.Context, in RescheduleInput) (Booking, error) {
	if !in.AnyResource {
		return e.rescheduleOnce(ctx, in)
	}
	cur, err := e.Get(ctx, in.ProviderID, in.BookingID)
	if err != nil {
		return Booking{}, err
	}
	ids, err := e.sameTimeSlots(ctx, in.ProviderID, in.NewSlotID)
	if err != nil {
		return Booking{}, err
	}
	if slices.Contains(ids, cur.SlotID) {
		return Booking{}, ErrSameSlot
	}
	for i, id := range ids {
		s, err := store.New(e.db).GetSlot(ctx, store.GetSlotParams{ID: id, ProviderID: in.ProviderID})
		if err != nil {
			return Booking{}, notFound(err)
		}
		if s.ResourceID == cur.ResourceID {
			ids = slices.Insert(slices.Delete(ids, i, i+1), 0, id)
			break
		}
	}
	var out Booking
	err = firstFree(ids, func(slotID int64) error {
		in.NewSlotID = slotID
		var err error
		out, err = e.rescheduleOnce(ctx, in)
		return err
	})
	return out, err
}

func (e *Engine) rescheduleOnce(ctx context.Context, in RescheduleInput) (Booking, error) {
	var out Booking
	err := e.withBooking(ctx, in.ProviderID, in.BookingID, []int64{in.NewSlotID}, func(tx pgx.Tx, q *store.Queries, l locked) error {
		bk := l.booking
		if bk.SlotID == in.NewSlotID {
			return ErrSameSlot
		}
		if Status(bk.Status) != StatusConfirmed {
			return &TransitionError{From: Status(bk.Status), To: StatusConfirmed}
		}
		oldSlot, newSlot := l.slots[bk.SlotID], l.slots[in.NewSlotID]
		if newSlot.ServiceID != oldSlot.ServiceID {
			return ErrDifferentService
		}
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: oldSlot.ServiceID, ProviderID: in.ProviderID})
		if err != nil {
			return err
		}
		if err := CheckTransition(StatusConfirmed, StatusCancelled, in.Actor.Kind, e.clock.Now(),
			oldSlot.StartTime, minutes(svc.CancelCutoffMinutes)); err != nil {
			return err
		}
		if err := e.checkBookable(newSlot, svc, in.Actor.Kind); err != nil {
			return err
		}
		if err := checkDoesService(ctx, q, newSlot); err != nil {
			return err
		}
		if err := checkSpots(newSlot, int(bk.Quantity)); err != nil {
			return err
		}
		before, err := getBooking(ctx, q, in.ProviderID, bk.ID)
		if err != nil {
			return err
		}

		count, err := q.AddBookedCount(ctx, store.AddBookedCountParams{Delta: -bk.Quantity, ID: oldSlot.ID, ProviderID: in.ProviderID})
		if err != nil {
			return err
		}
		if err := releaseIfUnused(ctx, q, oldSlot, count); err != nil {
			return err
		}
		if err := ReserveSlotTx(ctx, tx, newSlot); err != nil {
			return err
		}
		if _, err := q.AddBookedCount(ctx, store.AddBookedCountParams{Delta: bk.Quantity, ID: newSlot.ID, ProviderID: in.ProviderID}); err != nil {
			return err
		}
		if err := q.MoveBooking(ctx, store.MoveBookingParams{SlotID: newSlot.ID, ID: bk.ID, ProviderID: in.ProviderID}); err != nil {
			return err
		}

		if out, err = getBooking(ctx, q, in.ProviderID, bk.ID); err != nil {
			return err
		}
		if err := audit(ctx, q, in.ProviderID, in.Actor, "booking.reschedule", "booking", bk.ID, auditState(before), auditState(out)); err != nil {
			return err
		}
		if err := notifyOtherSide(ctx, q, out, in.Actor, "rescheduled", ""); err != nil {
			return err
		}
		return e.runHooks(ctx, tx, Event{Kind: EventRescheduled, Booking: out, Actor: in.Actor})
	})
	return out, err
}

// CheckIn marks the booking with this code as attended (the code is shown
// at the venue, or scanned from the ticket QR).
func (e *Engine) CheckIn(ctx context.Context, providerID int64, code string, by Actor) (Booking, error) {
	id, err := store.New(e.db).GetBookingIDByCode(ctx, store.GetBookingIDByCodeParams{
		ProviderID: providerID, Code: NormalizeCode(code),
	})
	if err != nil {
		return Booking{}, notFound(err)
	}
	return e.setAttendance(ctx, providerID, id, StatusAttended, by)
}

// MarkAttended marks a booking as attended (a tap on the Today screen), or
// corrects a no-show to attended.
func (e *Engine) MarkAttended(ctx context.Context, providerID, bookingID int64, by Actor) (Booking, error) {
	return e.setAttendance(ctx, providerID, bookingID, StatusAttended, by)
}

// MarkNoShow marks a booking as a no-show (only after it started), or
// corrects an attended booking to no-show.
func (e *Engine) MarkNoShow(ctx context.Context, providerID, bookingID int64, by Actor) (Booking, error) {
	return e.setAttendance(ctx, providerID, bookingID, StatusNoShow, by)
}

func (e *Engine) setAttendance(ctx context.Context, providerID, bookingID int64, to Status, by Actor) (Booking, error) {
	var out Booking
	err := e.withBooking(ctx, providerID, bookingID, nil, func(tx pgx.Tx, q *store.Queries, l locked) error {
		from := Status(l.booking.Status)
		now := e.clock.Now()
		if err := CheckTransition(from, to, by.Kind, now, l.slots[l.booking.SlotID].StartTime, 0); err != nil {
			return err
		}
		before, err := getBooking(ctx, q, providerID, bookingID)
		if err != nil {
			return err
		}
		if err := q.SetBookingStatus(ctx, store.SetBookingStatusParams{
			Status: string(to), ChangedAt: now, ID: bookingID, ProviderID: providerID,
		}); err != nil {
			return err
		}
		if out, err = getBooking(ctx, q, providerID, bookingID); err != nil {
			return err
		}
		action := "booking." + string(to)
		if from != StatusConfirmed {
			action = "booking.correct"
		}
		if err := audit(ctx, q, providerID, by, action, "booking", bookingID, auditState(before), auditState(out)); err != nil {
			return err
		}
		return e.runHooks(ctx, tx, Event{Kind: EventAttendance, Booking: out, Actor: by})
	})
	return out, err
}

// CancelSlotInput cancels a whole time (sick day, event cancelled).
type CancelSlotInput struct {
	ProviderID int64
	SlotID     int64
	Actor      Actor
	Reason     string
	// OnlyIfEmpty refuses with ErrHasBookings instead of cancelling bookings.
	OnlyIfEmpty bool
}

// CancelSlot cancels a slot that hasn't started and every confirmed booking
// in it, and returns the cancelled bookings so the provider gets a call
// list. Each customer's booking page shows the cancellation and the reason.
func (e *Engine) CancelSlot(ctx context.Context, in CancelSlotInput) ([]Booking, error) {
	if in.Actor.Kind == ActorCustomer {
		return nil, ErrNotAllowed
	}
	reason := cleanReason(in.Reason)
	var affected []Booking
	err := e.inTx(ctx, func(tx pgx.Tx, q *store.Queries) error {
		slot, err := q.GetSlot(ctx, store.GetSlotParams{ID: in.SlotID, ProviderID: in.ProviderID})
		if err != nil {
			return notFound(err)
		}
		if err := LockResourceTx(ctx, q, in.ProviderID, slot.ResourceID); err != nil {
			return err
		}
		slots, err := lockSlots(ctx, q, in.ProviderID, slot.ID)
		if err != nil {
			return err
		}
		slot = slots[slot.ID]
		now := e.clock.Now()
		if slot.Status == "cancelled" {
			return ErrSlotCancelled
		}
		if !now.Before(slot.StartTime) {
			return ErrAlreadyStarted
		}

		if in.OnlyIfEmpty {
			bookings, err := q.LockSlotBookings(ctx, store.LockSlotBookingsParams{ProviderID: in.ProviderID, SlotID: slot.ID})
			if err != nil {
				return err
			}
			if len(bookings) > 0 {
				return ErrHasBookings
			}
		}
		count, cancelled, err := e.cancelSlotBookings(ctx, tx, q, slot, in.Actor, reason, now)
		if err != nil {
			return err
		}
		affected = cancelled
		if err := q.SetSlotStatus(ctx, store.SetSlotStatusParams{
			Status: "cancelled", CancelReason: &reason, ID: slot.ID, ProviderID: in.ProviderID,
		}); err != nil {
			return err
		}
		prevStatus := slot.Status
		slot.Status = "cancelled"
		if err := releaseIfUnused(ctx, q, slot, count); err != nil {
			return err
		}
		return audit(ctx, q, in.ProviderID, in.Actor, "slot.cancel", "slot", slot.ID,
			map[string]any{"status": prevStatus},
			map[string]any{"status": "cancelled", "reason": reason, "bookings_cancelled": len(cancelled)})
	})
	if err != nil {
		return nil, err
	}
	return affected, nil
}

// cancelSlotBookings cancels every confirmed booking of one slot, tells the
// customers, and returns how many spots are still taken (visits already
// checked in). The caller holds the resource and slot locks and releases the
// slot's time.
func (e *Engine) cancelSlotBookings(ctx context.Context, tx pgx.Tx, q *store.Queries, slot store.Slot, by Actor, reason string, now time.Time) (int32, []Booking, error) {
	bookings, err := q.LockSlotBookings(ctx, store.LockSlotBookingsParams{ProviderID: slot.ProviderID, SlotID: slot.ID})
	if err != nil {
		return 0, nil, err
	}
	count, out := slot.BookedCount, make([]Booking, 0, len(bookings))
	for _, bk := range bookings {
		before, err := getBooking(ctx, q, slot.ProviderID, bk.ID)
		if err != nil {
			return 0, nil, err
		}
		if err := cancelLocked(ctx, q, bk, by, reason, now); err != nil {
			return 0, nil, err
		}
		if count, err = q.AddBookedCount(ctx, store.AddBookedCountParams{Delta: -bk.Quantity, ID: slot.ID, ProviderID: slot.ProviderID}); err != nil {
			return 0, nil, err
		}
		after, err := getBooking(ctx, q, slot.ProviderID, bk.ID)
		if err != nil {
			return 0, nil, err
		}
		if err := audit(ctx, q, slot.ProviderID, by, "booking.cancel", "booking", bk.ID, auditState(before), auditState(after)); err != nil {
			return 0, nil, err
		}
		if err := notify(ctx, q, slot.ProviderID, recipientCustomer, bk.ID, "cancelled", reason); err != nil {
			return 0, nil, err
		}
		if err := e.runHooks(ctx, tx, Event{Kind: EventCancelled, Booking: after, Actor: by}); err != nil {
			return 0, nil, err
		}
		out = append(out, after)
	}
	return count, out, nil
}

// Get returns one of the provider's bookings.
func (e *Engine) Get(ctx context.Context, providerID, bookingID int64) (Booking, error) {
	return getBooking(ctx, store.New(e.db), providerID, bookingID)
}

// FindByManageToken returns the booking behind a manage link.
func (e *Engine) FindByManageToken(ctx context.Context, token string) (Booking, error) {
	q := store.New(e.db)
	ref, err := q.GetBookingRefByTokenHash(ctx, hashToken(token))
	if err != nil {
		return Booking{}, notFound(err)
	}
	return getBooking(ctx, q, ref.ProviderID, ref.ID)
}

// FindByCode returns the provider's booking with this code.
func (e *Engine) FindByCode(ctx context.Context, providerID int64, code string) (Booking, error) {
	q := store.New(e.db)
	id, err := q.GetBookingIDByCode(ctx, store.GetBookingIDByCodeParams{ProviderID: providerID, Code: NormalizeCode(code)})
	if err != nil {
		return Booking{}, notFound(err)
	}
	return getBooking(ctx, q, providerID, id)
}

// ManageToken returns the manage-link token of a booking whose customer has
// proved who they are another way ("Find my booking": phone + code). Only
// the token's hash is stored, so it is derived again from the booking's key.
//
// If TokenKey has changed since the booking was made, the derived token no
// longer matches. The booking then moves to the new link (audited), because
// the old token can't be recovered.
func (e *Engine) ManageToken(ctx context.Context, providerID, bookingID int64) (string, error) {
	ref, err := store.New(e.db).GetBookingLinkRef(ctx, store.GetBookingLinkRefParams{ID: bookingID, ProviderID: providerID})
	if err != nil {
		return "", notFound(err)
	}
	token := e.manageToken(providerID, ref.IdempotencyKey)
	hash := hashToken(token)
	if bytes.Equal(hash, ref.ManageTokenHash) {
		return token, nil
	}
	err = e.withBooking(ctx, providerID, bookingID, nil, func(_ pgx.Tx, q *store.Queries, _ locked) error {
		if err := q.SetManageTokenHash(ctx, store.SetManageTokenHashParams{
			ManageTokenHash: hash, ID: bookingID, ProviderID: providerID,
		}); err != nil {
			return err
		}
		return audit(ctx, q, providerID, Customer, "booking.new_link", "booking", bookingID, nil, nil)
	})
	if err != nil {
		return "", err
	}
	return token, nil
}

// CurrentToken returns the manage-link token if it can be derived, or ""
// (after TokenKey changed). Unlike ManageToken it never replaces the link the
// customer has saved.
func (e *Engine) CurrentToken(ctx context.Context, providerID, bookingID int64) (string, error) {
	ref, err := store.New(e.db).GetBookingLinkRef(ctx, store.GetBookingLinkRefParams{ID: bookingID, ProviderID: providerID})
	if err != nil {
		return "", notFound(err)
	}
	token := e.manageToken(providerID, ref.IdempotencyKey)
	if !bytes.Equal(hashToken(token), ref.ManageTokenHash) {
		return "", nil
	}
	return token, nil
}

// Update is one entry on the customer's booking page: something the
// provider did or said.
type Update struct {
	Kind    string // cancelled, rescheduled, reminder, message
	Message string
	At      time.Time
}

// CustomerUpdates returns the booking's updates for the customer, newest first.
func (e *Engine) CustomerUpdates(ctx context.Context, providerID, bookingID int64) ([]Update, error) {
	rows, err := store.New(e.db).ListCustomerUpdates(ctx, store.ListCustomerUpdatesParams{ProviderID: providerID, BookingID: bookingID})
	if err != nil {
		return nil, err
	}
	out := make([]Update, 0, len(rows))
	for _, r := range rows {
		out = append(out, Update{Kind: r.Kind, Message: r.Message, At: r.CreatedAt.UTC()})
	}
	return out, nil
}

// ---- shared helpers ----

// locked is a booking with its locks held.
type locked struct {
	booking store.Booking
	slots   map[int64]store.Slot // the booking's slot plus any extra slots asked for
}

var errMoved = errors.New("booking: moved during locking")

// withBooking runs fn in a transaction holding, in this order: the resource
// locks (ascending ID), the slot locks (the booking's slot plus extraSlots,
// ascending ID), then the booking row. This is the one lock order for every
// change (PLAN.md §6 rule 1), so concurrent changes can't deadlock.
//
// The booking's slot is read before it is locked; if a concurrent
// reschedule moved it in between, the transaction is retried.
func (e *Engine) withBooking(ctx context.Context, providerID, bookingID int64, extraSlots []int64,
	fn func(pgx.Tx, *store.Queries, locked) error) error {
	for range 3 {
		err := e.inTx(ctx, func(tx pgx.Tx, q *store.Queries) error {
			cur, err := q.GetBookingDetail(ctx, store.GetBookingDetailParams{ID: bookingID, ProviderID: providerID})
			if err != nil {
				return notFound(err)
			}
			slotIDs := append([]int64{cur.SlotID}, extraSlots...)
			resources := []int64{cur.ResourceID}
			for _, id := range extraSlots {
				s, err := q.GetSlot(ctx, store.GetSlotParams{ID: id, ProviderID: providerID})
				if err != nil {
					return notFound(err)
				}
				resources = append(resources, s.ResourceID)
			}
			slices.Sort(resources)
			for _, r := range slices.Compact(resources) {
				if err := LockResourceTx(ctx, q, providerID, r); err != nil {
					return err
				}
			}
			slots, err := lockSlots(ctx, q, providerID, slotIDs...)
			if err != nil {
				return err
			}
			bk, err := q.LockBooking(ctx, store.LockBookingParams{ID: bookingID, ProviderID: providerID})
			if err != nil {
				return notFound(err)
			}
			if bk.SlotID != cur.SlotID {
				return errMoved
			}
			return fn(tx, q, locked{booking: bk, slots: slots})
		})
		if !errors.Is(err, errMoved) {
			return err
		}
	}
	return errors.New("booking: changed by someone else too many times, try again")
}

func cancelLocked(ctx context.Context, q *store.Queries, bk store.Booking, by Actor, reason string, now time.Time) error {
	cancelledBy := ActorProvider // the system acts on the provider's behalf
	if by.Kind == ActorCustomer {
		cancelledBy = ActorCustomer
	}
	n, err := q.CancelBooking(ctx, store.CancelBookingParams{
		CancelledBy: string(cancelledBy), CancelReason: reason, ChangedAt: now, ID: bk.ID, ProviderID: bk.ProviderID,
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return &TransitionError{From: Status(bk.Status), To: StatusCancelled}
	}
	return nil
}

func cleanReason(s string) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > 500 {
		s = strings.TrimSpace(string([]rune(s)[:500]))
	}
	return s
}

func minutes(n int32) time.Duration { return time.Duration(n) * time.Minute }
func days(n int32) time.Duration    { return time.Duration(n) * 24 * time.Hour }

// MoveUpcoming moves the bookings still to come from one person or place to
// the same times with another, for two names of one real place. The ones that
// can't move, because something else is on there then, stay and are returned.
func (e *Engine) MoveUpcoming(ctx context.Context, providerID, from, to int64, by Actor) (moved int, left []Booking, err error) {
	rows, err := store.New(e.db).ListUpcomingAt(ctx, store.ListUpcomingAtParams{ProviderID: providerID, FromID: from, ToID: to, Now: e.clock.Now()})
	if err != nil {
		return 0, nil, err
	}
	for _, r := range rows {
		err := ErrSlotUnavailable
		if r.OtherSlotID != 0 {
			_, err = e.Reschedule(ctx, RescheduleInput{ProviderID: providerID, BookingID: r.ID, NewSlotID: r.OtherSlotID, Actor: by})
		}
		switch {
		case err == nil:
			moved++
		case errors.Is(err, ErrSlotUnavailable), errors.Is(err, ErrSlotFull), errors.Is(err, ErrTooFewSpots), errors.Is(err, ErrTimeTaken),
			errors.Is(err, ErrAlreadyStarted), errors.Is(err, ErrInvalidTransition):
			b, err := e.Get(ctx, providerID, r.ID)
			if err != nil {
				return moved, left, err
			}
			left = append(left, b)
		default:
			return moved, left, err
		}
	}
	return moved, left, nil
}
