package booking

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/platform/clock"
	"bookingapp/internal/store"
)

// EventKind names a booking change passed to Hooks.
type EventKind string

const (
	EventCreated     EventKind = "created"
	EventCancelled   EventKind = "cancelled"
	EventRescheduled EventKind = "rescheduled"
	EventAttendance  EventKind = "attendance" // attended / no_show (and corrections)
	EventMessage     EventKind = "message"    // the provider wrote to the customer
)

// Event describes one booking change, inside its transaction.
type Event struct {
	Kind    EventKind
	Booking Booking // state after the change
	Actor   Actor
}

// Hooks runs extra work inside the booking transaction, so it commits or
// rolls back together with the booking. internal/notify uses it to enqueue web
// push and reminder jobs with river's InsertTx. The in-site notification rows are
// written by the engine itself.
type Hooks interface {
	BookingChanged(ctx context.Context, tx pgx.Tx, ev Event) error
}

// Config wires an Engine.
type Config struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	// TokenKey derives manage-link tokens (see Created.ManageToken). At
	// least 32 bytes. After changing it, existing links keep working, but
	// "Find my booking" gives older bookings a new link (see ManageToken).
	TokenKey []byte
	Hooks    Hooks // optional
}

// Engine is the booking engine (PLAN.md §7). It is safe for concurrent use.
type Engine struct {
	db       *pgxpool.Pool
	clock    clock.Clock
	tokenKey []byte
	hooks    Hooks
}

// New returns an Engine.
func New(cfg Config) (*Engine, error) {
	if cfg.DB == nil || cfg.Clock == nil {
		return nil, errors.New("booking: DB and Clock are required")
	}
	if len(cfg.TokenKey) < 32 {
		return nil, errors.New("booking: TokenKey must be at least 32 bytes")
	}
	return &Engine{db: cfg.DB, clock: cfg.Clock, tokenKey: slices.Clone(cfg.TokenKey), hooks: cfg.Hooks}, nil
}

var e164 = regexp.MustCompile(`^\+[1-9][0-9]{6,14}$`)

// Create books quantity spots in a slot for a customer (PLAN.md §7).
//
// A retry with an idempotency key that was already used returns the
// existing booking (Created.Replayed) instead of an error.
func (e *Engine) Create(ctx context.Context, in CreateInput) (Created, error) {
	if err := validateCreate(&in); err != nil {
		return Created{}, err
	}
	token := e.manageToken(in.ProviderID, in.IdempotencyKey)

	// Fast path for retries, without taking any lock.
	if c, ok, err := e.replay(ctx, e.db, in.ProviderID, in.IdempotencyKey, token); err != nil || ok {
		return c, err
	}

	var (
		id       int64
		replayed bool
	)
	slotIDs := []int64{in.SlotID}
	if in.AnyResource {
		ids, err := e.sameTimeSlots(ctx, in.ProviderID, in.SlotID)
		if err != nil {
			return Created{}, err
		}
		slotIDs = ids
	}
	// One transaction per try, so only one resource is ever locked at once.
	err := firstFree(slotIDs, func(slotID int64) error {
		in.SlotID = slotID
		var err error
		id, replayed, err = e.createOnce(ctx, in, token)
		return err
	})
	if isUnique(err, "bookings_provider_id_idempotency_key_key") {
		// Lost a race with a concurrent retry that locked another resource.
		c, ok, rerr := e.replay(ctx, e.db, in.ProviderID, in.IdempotencyKey, token)
		if rerr == nil && ok {
			return c, nil
		}
	}
	if err != nil {
		return Created{}, err
	}
	b, err := getBooking(ctx, store.New(e.db), in.ProviderID, id)
	if err != nil {
		return Created{}, err
	}
	return Created{Booking: b, ManageToken: token, Replayed: replayed}, nil
}

// createOnce books one slot in one transaction.
func (e *Engine) createOnce(ctx context.Context, in CreateInput, token string) (id int64, replayed bool, err error) {
	err = e.inTx(ctx, func(tx pgx.Tx, q *store.Queries) error {
		slot, err := q.GetSlot(ctx, store.GetSlotParams{ID: in.SlotID, ProviderID: in.ProviderID})
		if err != nil {
			return notFound(err)
		}
		if err := LockResourceTx(ctx, q, in.ProviderID, slot.ResourceID); err != nil {
			return err
		}
		// Re-check under the lock: a concurrent retry may have just won.
		if existing, err := q.GetBookingIDByIdempotencyKey(ctx, store.GetBookingIDByIdempotencyKeyParams{
			ProviderID: in.ProviderID, IdempotencyKey: in.IdempotencyKey,
		}); err == nil {
			id, replayed = existing, true
			return nil
		} else if !errors.Is(err, pgx.ErrNoRows) {
			return err
		}

		slots, err := lockSlots(ctx, q, in.ProviderID, slot.ID)
		if err != nil {
			return err
		}
		slot = slots[slot.ID]
		svc, err := q.GetService(ctx, store.GetServiceParams{ID: slot.ServiceID, ProviderID: in.ProviderID})
		if err != nil {
			return err
		}
		if err := e.checkBookable(slot, svc, in.Actor.Kind); err != nil {
			return err
		}
		if err := checkDoesService(ctx, q, slot); err != nil {
			return err
		}
		provider, err := q.GetProvider(ctx, in.ProviderID)
		if err != nil {
			return err
		}
		if provider.ArchivedAt != nil {
			return ErrSlotUnavailable
		}
		if in.Actor.Kind == ActorCustomer && in.Quantity > int(svc.MaxPerBooking) {
			return ErrTooMany
		}
		if err := checkSpots(slot, in.Quantity); err != nil {
			return err
		}
		if err := ReserveSlotTx(ctx, tx, slot); err != nil {
			return err
		}

		customerID, err := q.UpsertCustomer(ctx, store.UpsertCustomerParams{
			ProviderID: in.ProviderID, Name: in.Customer.Name, Phone: &in.Customer.Phone,
		})
		if err != nil {
			return err
		}
		if in.Actor.Kind == ActorCustomer {
			if err := e.checkCustomerLimits(ctx, q, provider, customerID, in.Customer.Phone); err != nil {
				return err
			}
		}
		id, err = insertBooking(ctx, tx, store.InsertBookingParams{
			ProviderID:      in.ProviderID,
			SlotID:          slot.ID,
			CustomerID:      customerID,
			Quantity:        int32(in.Quantity),
			ManageTokenHash: hashToken(token),
			IdempotencyKey:  in.IdempotencyKey,
			ServiceName:     svc.Name,
			PriceMinor:      svc.PriceMinor,
			Currency:        provider.Currency,
			CreatedVia:      string(in.Via),
		})
		if err != nil {
			return err
		}
		if _, err := q.AddBookedCount(ctx, store.AddBookedCountParams{
			Delta: int32(in.Quantity), ID: slot.ID, ProviderID: in.ProviderID,
		}); err != nil {
			return err
		}

		b, err := getBooking(ctx, q, in.ProviderID, id)
		if err != nil {
			return err
		}
		if err := audit(ctx, q, in.ProviderID, in.Actor, "booking.create", "booking", id, nil, auditState(b)); err != nil {
			return err
		}
		if in.Via == ViaOnline {
			if err := notify(ctx, q, in.ProviderID, recipientProvider, id, "new_booking", ""); err != nil {
				return err
			}
		}
		return e.runHooks(ctx, tx, Event{Kind: EventCreated, Booking: b, Actor: in.Actor})
	})
	return id, replayed, err
}

// sameTimeSlots returns the open slots at the given slot's start time, one
// per person or place that does the service, least busy that day first.
func (e *Engine) sameTimeSlots(ctx context.Context, providerID, slotID int64) ([]int64, error) {
	q := store.New(e.db)
	if _, err := q.GetSlot(ctx, store.GetSlotParams{ID: slotID, ProviderID: providerID}); err != nil {
		return nil, notFound(err)
	}
	return q.ListSameTimeSlots(ctx, store.ListSameTimeSlotsParams{SlotID: slotID, ProviderID: providerID})
}

// firstFree tries slots in order until one works. It moves on only when
// that one person or place can't take the booking; any other error stops it.
// When nobody can, the error says how many spots the best option had left,
// if any had some.
func firstFree(slotIDs []int64, try func(slotID int64) error) error {
	result := ErrSlotUnavailable
	most := 0
	for i, id := range slotIDs {
		err := try(id)
		var few *TooFewSpotsError
		switch {
		case errors.As(err, &few):
			if few.Left > most {
				result, most = err, few.Left
			}
		case errors.Is(err, ErrSlotFull), errors.Is(err, ErrTimeTaken), errors.Is(err, ErrSlotUnavailable):
			if i == 0 {
				result = err
			}
		default:
			return err
		}
	}
	return result
}

// checkDoesService: the slot's person or place still works here and still
// does this service.
func checkDoesService(ctx context.Context, q *store.Queries, slot store.Slot) error {
	ok, err := q.ResourceDoesService(ctx, store.ResourceDoesServiceParams{
		ProviderID: slot.ProviderID, ServiceID: slot.ServiceID, ResourceID: slot.ResourceID,
	})
	if err == nil && !ok {
		err = ErrSlotUnavailable
	}
	return err
}

func validateCreate(in *CreateInput) error {
	in.Customer.Name = strings.TrimSpace(in.Customer.Name)
	in.Customer.Phone = strings.TrimSpace(in.Customer.Phone)
	switch {
	case in.ProviderID <= 0 || in.SlotID <= 0:
		return ErrNotFound
	case in.Customer.Name == "":
		return &InputError{Field: "name", Problem: "required"}
	case utf8.RuneCountInString(in.Customer.Name) > 100:
		return &InputError{Field: "name", Problem: "longer than 100 characters"}
	case !e164.MatchString(in.Customer.Phone):
		return &InputError{Field: "phone", Problem: "not in E.164 format"}
	case in.Quantity < 1:
		return &InputError{Field: "quantity", Problem: "must be at least 1"}
	case len(in.IdempotencyKey) < 16 || len(in.IdempotencyKey) > 100:
		return &InputError{Field: "idempotency_key", Problem: "must be 16–100 characters"}
	case in.Via != ViaOnline && in.Via != ViaProvider:
		return &InputError{Field: "via", Problem: "unknown"}
	}
	if in.Actor.Kind == "" {
		in.Actor = Customer
		if in.Via == ViaProvider {
			in.Actor = Provider
		}
	}
	if in.Via == ViaOnline && in.Actor.Kind != ActorCustomer {
		return &InputError{Field: "actor", Problem: "online bookings are made by the customer"}
	}
	return nil
}

// replay returns the booking already created with this idempotency key.
func (e *Engine) replay(ctx context.Context, db store.DBTX, providerID int64, key, token string) (Created, bool, error) {
	q := store.New(db)
	id, err := q.GetBookingIDByIdempotencyKey(ctx, store.GetBookingIDByIdempotencyKeyParams{
		ProviderID: providerID, IdempotencyKey: key,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Created{}, false, nil
	}
	if err != nil {
		return Created{}, false, err
	}
	b, err := getBooking(ctx, q, providerID, id)
	if err != nil {
		return Created{}, false, err
	}
	return Created{Booking: b, ManageToken: token, Replayed: true}, true, nil
}

// checkBookable: the slot is open, its service is active, and the time is
// still bookable by this actor. Customers must respect the online booking
// window; the provider (phone call, walk-in) may book until the slot ends.
func (e *Engine) checkBookable(slot store.Slot, svc store.Service, by ActorKind) error {
	if slot.Status != "open" || svc.ArchivedAt != nil {
		return ErrSlotUnavailable
	}
	now := e.clock.Now()
	if by == ActorCustomer {
		return CheckWindow(now, slot.StartTime, minutes(svc.MinNoticeMinutes), days(svc.MaxAdvanceDays))
	}
	if !now.Before(slot.EndTime) {
		return ErrSlotUnavailable
	}
	return nil
}

// checkCustomerLimits applies the business's limits on online bookings. The
// upsert before it locked the customer's row, so two bookings at once for
// one phone number are counted one after the other.
func (e *Engine) checkCustomerLimits(ctx context.Context, q *store.Queries, p store.Provider, customerID int64, phone string) error {
	blocked, err := q.IsPhoneBlocked(ctx, store.IsPhoneBlockedParams{ProviderID: p.ID, Phone: phone})
	if err != nil {
		return err
	}
	if blocked {
		return ErrPhoneBlocked
	}
	n, err := q.CountCustomerUpcoming(ctx, store.CountCustomerUpcomingParams{ProviderID: p.ID, CustomerID: customerID, Now: e.clock.Now()})
	if err != nil {
		return err
	}
	if n >= int64(p.MaxUpcoming) {
		return ErrTooManyUpcoming
	}
	return nil
}

func checkSpots(slot store.Slot, quantity int) error {
	left := int(slot.Capacity - slot.BookedCount)
	switch {
	case left <= 0:
		return ErrSlotFull
	case quantity > left:
		return &TooFewSpotsError{Left: left}
	}
	return nil
}

// insertBooking inserts with a fresh random code, retrying on the rare code
// collision inside a savepoint so the transaction stays usable.
func insertBooking(ctx context.Context, tx pgx.Tx, p store.InsertBookingParams) (int64, error) {
	for attempt := 0; ; attempt++ {
		p.Code = newCode()
		sp, err := tx.Begin(ctx)
		if err != nil {
			return 0, err
		}
		id, err := store.New(sp).InsertBooking(ctx, p)
		if err == nil {
			return id, sp.Commit(ctx)
		}
		_ = sp.Rollback(ctx)
		if !isUnique(err, "bookings_provider_id_code_key") || attempt == 4 {
			return 0, err
		}
	}
}

// inTx runs fn in one READ COMMITTED transaction. Row locks (FOR UPDATE)
// give the isolation the engine needs, and always re-read the latest
// committed row after waiting.
func (e *Engine) inTx(ctx context.Context, fn func(pgx.Tx, *store.Queries) error) error {
	return pgx.BeginTxFunc(ctx, e.db, pgx.TxOptions{IsoLevel: pgx.ReadCommitted}, func(tx pgx.Tx) error {
		return fn(tx, store.New(tx))
	})
}

func (e *Engine) runHooks(ctx context.Context, tx pgx.Tx, ev Event) error {
	if e.hooks == nil {
		return nil
	}
	if err := e.hooks.BookingChanged(ctx, tx, ev); err != nil {
		return fmt.Errorf("booking hooks: %w", err)
	}
	return nil
}

// lockSlots locks slots in ascending ID order (after the resource lock) and
// returns them by ID. Every requested slot must exist for the provider.
func lockSlots(ctx context.Context, q *store.Queries, providerID int64, ids ...int64) (map[int64]store.Slot, error) {
	ids = slices.Clone(ids)
	slices.Sort(ids)
	ids = slices.Compact(ids)
	rows, err := q.LockSlots(ctx, store.LockSlotsParams{ProviderID: providerID, Ids: ids})
	if err != nil {
		return nil, err
	}
	if len(rows) != len(ids) {
		return nil, ErrNotFound
	}
	m := make(map[int64]store.Slot, len(rows))
	for _, s := range rows {
		m[s.ID] = s
	}
	return m, nil
}

func getBooking(ctx context.Context, q *store.Queries, providerID, id int64) (Booking, error) {
	row, err := q.GetBookingDetail(ctx, store.GetBookingDetailParams{ID: id, ProviderID: providerID})
	if err != nil {
		return Booking{}, notFound(err)
	}
	return bookingFromRow(row), nil
}

func notFound(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

func isUnique(err error, constraint string) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505" && pg.ConstraintName == constraint
}

func isExclusion(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23P01" && pg.ConstraintName == "busy_blocks_no_overlap"
}
