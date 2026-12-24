package booking

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"bookingapp/internal/store"
)

// Running the day: lists for the provider, cancelling a whole day, and
// contact with customers.

// Between returns every booking that starts in [from, to), cancelled ones
// included, by time.
func (e *Engine) Between(ctx context.Context, providerID int64, from, to time.Time) ([]Booking, error) {
	rows, err := store.New(e.db).ListBookingsBetween(ctx, store.ListBookingsBetweenParams{ProviderID: providerID, FromTime: from, ToTime: to})
	return bookingList(rows, err, func(r store.ListBookingsBetweenRow) Booking { return bookingFromRow(store.GetBookingDetailRow(r)) })
}

// Search finds bookings by part of a name, part of a phone number, or the
// booking code. Latest visits first, at most 50.
func (e *Engine) Search(ctx context.Context, providerID int64, text string) ([]Booking, error) {
	text = strings.TrimSpace(text)
	if text == "" || strings.ContainsRune(text, 0) {
		return nil, nil
	}
	escape := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	p := store.SearchBookingsParams{ProviderID: providerID, NameLike: "%" + escape.Replace(text) + "%", Code: NormalizeCode(text)}
	digits := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, text)
	// Numbers are stored like +880171..., without the 0 or 00 people type first.
	// Only that is dropped: "0001" may be the last digits.
	if len(digits) >= 10 {
		digits = strings.TrimPrefix(digits, "00")
	}
	digits = strings.TrimPrefix(digits, "0")
	if len(digits) >= 3 && !strings.ContainsFunc(text, isLetter) {
		p.PhoneLike = "%" + digits + "%"
	}
	rows, err := store.New(e.db).SearchBookings(ctx, p)
	return bookingList(rows, err, func(r store.SearchBookingsRow) Booking { return bookingFromRow(store.GetBookingDetailRow(r)) })
}

func isLetter(r rune) bool { return r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r > 127 }

// ExportPage returns up to size bookings with an ID above afterID, oldest first.
func (e *Engine) ExportPage(ctx context.Context, providerID, afterID int64, size int) ([]Booking, error) {
	rows, err := store.New(e.db).ListBookingsForExport(ctx, store.ListBookingsForExportParams{ProviderID: providerID, AfterID: afterID, PageSize: int32(size)})
	return bookingList(rows, err, func(r store.ListBookingsForExportRow) Booking { return bookingFromRow(store.GetBookingDetailRow(r)) })
}

func bookingList[R any](rows []R, err error, convert func(R) Booking) ([]Booking, error) {
	if err != nil {
		return nil, err
	}
	out := make([]Booking, 0, len(rows))
	for _, r := range rows {
		out = append(out, convert(r))
	}
	return out, nil
}

// CancelDayInput cancels what is left of a day (sick day) for some or all
// people or places. [Start, End) is the local day.
type CancelDayInput struct {
	ProviderID  int64
	ResourceIDs []int64
	Start, End  time.Time
	Actor       Actor
	Reason      string // shown to the customers
}

// CancelDay cancels every confirmed booking that hasn't started and blocks
// the rest of the day as time off, in one transaction: nobody can book a time
// that was just cancelled. Visits already started or checked in stay as they
// are. It returns the cancelled bookings by time, for the call list.
func (e *Engine) CancelDay(ctx context.Context, in CancelDayInput) ([]Booking, error) {
	if in.Actor.Kind == ActorCustomer {
		return nil, ErrNotAllowed
	}
	if len(in.ResourceIDs) == 0 {
		return nil, ErrNotFound
	}
	ids := slices.Compact(slices.Sorted(slices.Values(in.ResourceIDs)))
	reason := cleanReason(in.Reason)
	var affected []Booking
	err := e.inTx(ctx, func(tx pgx.Tx, q *store.Queries) error {
		for _, id := range ids {
			if err := LockResourceTx(ctx, q, in.ProviderID, id); err != nil {
				return err
			}
		}
		now := e.clock.Now()
		start, end := in.Start.UTC(), in.End.UTC()
		if start.Before(now) {
			start = now.Truncate(time.Minute)
		}
		if !end.After(now) {
			return ErrAlreadyStarted
		}
		slotIDs, err := q.ListBookedSlotsStarting(ctx, store.ListBookedSlotsStartingParams{
			ProviderID: in.ProviderID, ResourceIds: ids, FromTime: start, ToTime: end,
		})
		if err != nil {
			return err
		}
		slots, err := lockSlots(ctx, q, in.ProviderID, slotIDs...)
		if err != nil {
			return err
		}
		for _, id := range slotIDs { // ascending
			slot := slots[id]
			if !now.Before(slot.StartTime) {
				continue
			}
			count, cancelled, err := e.cancelSlotBookings(ctx, tx, q, slot, in.Actor, reason, now)
			if err != nil {
				return err
			}
			if count > 0 {
				// Someone has checked in already, so the slot keeps its time.
				// Close it, or its other spots could still be booked.
				if err := q.SetSlotStatus(ctx, store.SetSlotStatusParams{Status: "closed", ID: slot.ID, ProviderID: in.ProviderID}); err != nil {
					return err
				}
			} else if err := releaseIfUnused(ctx, q, slot, count); err != nil {
				return err
			}
			affected = append(affected, cancelled...)
		}
		if err := q.ReleaseEmptyBlocksIn(ctx, store.ReleaseEmptyBlocksInParams{
			ProviderID: in.ProviderID, ResourceIds: ids, StartTime: start, EndTime: end,
		}); err != nil {
			return err
		}
		for _, id := range ids {
			if err := blockGaps(ctx, q, in, id, start, end); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(affected, func(a, b Booking) int { return a.Start.Compare(b.Start) })
	return affected, nil
}

// blockGaps adds time off around whatever still holds the time: a visit under
// way, or time off that was already there.
func blockGaps(ctx context.Context, q *store.Queries, in CancelDayInput, resourceID int64, start, end time.Time) error {
	busy, err := q.ListBlocksIn(ctx, store.ListBlocksInParams{ProviderID: in.ProviderID, ResourceID: resourceID, StartTime: start, EndTime: end})
	if err != nil {
		return err
	}
	block := func(from, to time.Time) error {
		if !to.After(from) {
			return nil
		}
		id, err := q.InsertTimeOff(ctx, store.InsertTimeOffParams{
			ProviderID: in.ProviderID, ResourceID: resourceID, StartTime: from, EndTime: to, Note: "Day cancelled",
		})
		if err != nil {
			return err
		}
		return audit(ctx, q, in.ProviderID, in.Actor, "time_off.create", "busy_block", id, nil,
			map[string]any{"resource_id": resourceID, "start": from, "end": to})
	}
	for _, b := range busy {
		if err := block(start, minTime(b.StartTime, end)); err != nil {
			return err
		}
		if b.EndTime.After(start) {
			start = b.EndTime.UTC()
		}
	}
	return block(start, end)
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a.UTC()
	}
	return b
}

// MarkReminded records that the provider sent the customer a reminder.
func (e *Engine) MarkReminded(ctx context.Context, providerID, bookingID int64, by Actor) (Booking, error) {
	return e.contact(ctx, providerID, bookingID, by, func(_ pgx.Tx, q *store.Queries, b Booking) error {
		if b.Status != StatusConfirmed {
			return &TransitionError{From: b.Status, To: StatusConfirmed}
		}
		if err := q.SetBookingReminded(ctx, store.SetBookingRemindedParams{RemindedAt: e.clock.Now(), ID: b.ID, ProviderID: providerID}); err != nil {
			return err
		}
		return audit(ctx, q, providerID, by, "booking.reminded", "booking", b.ID, nil, nil)
	})
}

// SendMessage puts a message from the provider on the customer's booking page.
func (e *Engine) SendMessage(ctx context.Context, providerID, bookingID int64, text string, by Actor) (Booking, error) {
	text = cleanReason(text)
	if text == "" {
		return Booking{}, &InputError{Field: "message", Problem: "required"}
	}
	return e.contact(ctx, providerID, bookingID, by, func(tx pgx.Tx, q *store.Queries, b Booking) error {
		if err := notify(ctx, q, providerID, recipientCustomer, b.ID, "message", text); err != nil {
			return err
		}
		if err := audit(ctx, q, providerID, by, "booking.message", "booking", b.ID, nil, nil); err != nil {
			return err
		}
		return e.runHooks(ctx, tx, Event{Kind: EventMessage, Booking: b, Actor: by})
	})
}

func (e *Engine) contact(ctx context.Context, providerID, bookingID int64, by Actor, fn func(pgx.Tx, *store.Queries, Booking) error) (Booking, error) {
	if by.Kind == ActorCustomer {
		return Booking{}, ErrNotAllowed
	}
	var out Booking
	err := e.withBooking(ctx, providerID, bookingID, nil, func(tx pgx.Tx, q *store.Queries, _ locked) error {
		b, err := getBooking(ctx, q, providerID, bookingID)
		if err != nil {
			return err
		}
		if err := fn(tx, q, b); err != nil {
			return err
		}
		out, err = getBooking(ctx, q, providerID, bookingID)
		return err
	})
	return out, err
}

// SetPhoneBlocked stops (or allows again) online bookings from the phone
// number of this booking's customer. Bookings already made stay.
func (e *Engine) SetPhoneBlocked(ctx context.Context, providerID, bookingID int64, block bool, by Actor) error {
	return e.inTx(ctx, func(_ pgx.Tx, q *store.Queries) error {
		b, err := getBooking(ctx, q, providerID, bookingID)
		if err != nil {
			return err
		}
		if b.CustomerPhone == "" {
			return ErrNotFound
		}
		action, change := "customer.unblock", q.UnblockPhone
		if block {
			action = "customer.block"
			change = func(ctx context.Context, p store.UnblockPhoneParams) (int64, error) {
				return q.BlockPhone(ctx, store.BlockPhoneParams(p))
			}
		}
		n, err := change(ctx, store.UnblockPhoneParams{ProviderID: providerID, Phone: b.CustomerPhone})
		if err != nil || n == 0 { // already so
			return err
		}
		return audit(ctx, q, providerID, by, action, "customer", b.CustomerID, nil, nil)
	})
}

// PhoneBlocked reports whether online bookings from this number are off.
func (e *Engine) PhoneBlocked(ctx context.Context, providerID int64, phone string) (bool, error) {
	return store.New(e.db).IsPhoneBlocked(ctx, store.IsPhoneBlockedParams{ProviderID: providerID, Phone: phone})
}

// AnonymizeCustomer removes a customer's personal data for good: name, phone
// number and anything written to them. Their bookings stay, without a name.
// It refuses with ErrHasBookings while they have an upcoming booking.
func (e *Engine) AnonymizeCustomer(ctx context.Context, providerID, customerID int64, by Actor) error {
	return e.inTx(ctx, func(_ pgx.Tx, q *store.Queries) error {
		// Booking online locks this row too, so no booking can slip in.
		c, err := q.LockCustomer(ctx, store.LockCustomerParams{ID: customerID, ProviderID: providerID})
		if err != nil {
			return notFound(err)
		}
		if c.AnonymizedAt != nil {
			return nil
		}
		now := e.clock.Now()
		n, err := q.CountCustomerUpcoming(ctx, store.CountCustomerUpcomingParams{ProviderID: providerID, CustomerID: customerID, Now: now})
		if err != nil {
			return err
		}
		if n > 0 {
			return ErrHasBookings
		}
		if err := q.AnonymizeCustomer(ctx, store.AnonymizeCustomerParams{At: now, ID: customerID, ProviderID: providerID}); err != nil {
			return err
		}
		if err := q.ClearCustomerMessages(ctx, store.ClearCustomerMessagesParams{ProviderID: providerID, CustomerID: customerID}); err != nil {
			return err
		}
		if err := q.ClearCustomerReasons(ctx, store.ClearCustomerReasonsParams{ProviderID: providerID, CustomerID: customerID}); err != nil {
			return err
		}
		if err := q.ClearCustomerAudit(ctx, store.ClearCustomerAuditParams{ProviderID: providerID, CustomerID: customerID}); err != nil {
			return err
		}
		if c.Phone != nil {
			if _, err := q.UnblockPhone(ctx, store.UnblockPhoneParams{ProviderID: providerID, Phone: *c.Phone}); err != nil {
				return err
			}
		}
		if err := q.DeleteCustomerPush(ctx, store.DeleteCustomerPushParams{ProviderID: providerID, CustomerID: customerID}); err != nil {
			return err
		}
		return audit(ctx, q, providerID, by, "customer.anonymize", "customer", customerID, nil, nil)
	})
}

// AnonymizeInactive removes the personal data of customers of every business
// whose last visit was before the given time. For the nightly job.
func (e *Engine) AnonymizeInactive(ctx context.Context, before time.Time) (int, error) {
	total := 0
	for {
		rows, err := store.New(e.db).ListInactiveCustomers(ctx, before)
		if err != nil {
			return total, err
		}
		for _, c := range rows {
			if err := e.AnonymizeCustomer(ctx, c.ProviderID, c.ID, System); err != nil {
				return total, err
			}
			total++
		}
		if len(rows) < 500 {
			return total, nil
		}
	}
}
