// Package billing is what owners pay for the site: a monthly subscription for
// each business. The first business starts with free months; every other one
// is closed until it is paid for.
//
// There is no payment company yet. Owners send the money themselves (bKash,
// Nagad) and type in the transaction ID; the operator checks that it arrived
// and confirms it with `app confirm-payment`.
package billing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/booking"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/store"
)

// Plans of a business (providers.plan).
const (
	None   = "none"   // never pays: demo businesses
	Unpaid = "unpaid" // an extra business before its first payment
	Trial  = "trial"
	Paid   = "paid"
)

// States of a payment.
const (
	Pending   = "pending"
	Confirmed = "confirmed"
	Rejected  = "rejected"
)

const (
	TrialMonths = 3
	// Grace is how long a page stays open after its last day.
	Grace = 7 * 24 * time.Hour
	// warning is how early the owner is told.
	warning = 14 * 24 * time.Hour
	// Currency of every payment: bKash and Nagad only move taka.
	Currency = "BDT"
)

// Months are the lengths an owner can pay for.
var Months = []int{1, 3, 6, 12}

var (
	ErrMonths    = errors.New("billing: not a length on offer")
	ErrReference = errors.New("billing: not a transaction ID")
	ErrUsed      = errors.New("billing: that transaction ID was used already")
	ErrPending   = errors.New("billing: another payment is still being checked")
	ErrDecided   = errors.New("billing: no payment with this number is waiting")
)

// Service keeps subscriptions. With an empty PayTo it is off: nobody can pay,
// so nothing closes.
type Service struct {
	DB    *pgxpool.Pool
	Clock clock.Clock
	Log   *slog.Logger
	PayTo string // shown to owners: "01711-000000 (bKash, Nagad)"
	Price int64  // a month, in the smallest unit
}

// On reports whether owners have to pay. A nil Service is off.
func (s *Service) On() bool { return s != nil && s.PayTo != "" }

// State is how a business's subscription stands now.
type State struct {
	Open    bool // customers can book
	Due     bool // time to pay: ending soon, late or closed
	Late    bool // past the last day
	Trial   bool
	Until   time.Time // the last day; zero: none
	CloseAt time.Time // when the page closes without a payment; zero: never, or closed from the start
}

// Check says how a business stands.
func (s *Service) Check(p store.Provider) State {
	if !s.On() || p.Plan == None {
		return State{Open: true}
	}
	if p.OpenUntil == nil {
		return State{Due: true}
	}
	now, until := s.Clock.Now(), *p.OpenUntil
	st := State{Trial: p.Plan == Trial, Until: until, CloseAt: until.Add(Grace)}
	st.Open = now.Before(st.CloseAt)
	st.Late = !now.Before(until)
	st.Due = !now.Before(until.Add(-warning))
	return st
}

var reference = regexp.MustCompile(`^[A-Z0-9]{6,20}$`)

// Submit records that the owner sent the money for some months. The same
// transaction ID again (double tap) changes nothing.
func (s *Service) Submit(ctx context.Context, providerID int64, months int, ref string) error {
	if !slices.Contains(Months, months) {
		return ErrMonths
	}
	ref = strings.ToUpper(strings.Join(strings.Fields(ref), ""))
	if !reference.MatchString(ref) {
		return ErrReference
	}
	var made *store.SubscriptionPayment
	err := pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.LockProvider(ctx, providerID); err != nil {
			return err
		}
		old, err := q.ListSubscriptionPayments(ctx, providerID)
		if err != nil {
			return err
		}
		for _, o := range old {
			if o.Status == Pending {
				if o.Reference == ref {
					return nil
				}
				return ErrPending
			}
		}
		p, err := q.InsertSubscriptionPayment(ctx, store.InsertSubscriptionPaymentParams{
			ProviderID: providerID, Months: int32(months), AmountMinor: s.Price * int64(months), Currency: Currency,
			Reference: ref, CreatedAt: s.Clock.Now(),
		})
		if isUnique(err) {
			return ErrUsed
		}
		if err != nil {
			return err
		}
		made = &p
		return booking.AuditTx(ctx, q, providerID, booking.Provider, "subscription.pay", "subscription_payment", p.ID, nil,
			map[string]any{"months": months, "amount_minor": p.AmountMinor, "reference": ref})
	})
	if err == nil && made != nil { // an error, so it reaches the operator (alert webhook)
		s.Log.Error(fmt.Sprintf("payment %d is waiting to be checked", made.ID),
			"problem", fmt.Sprintf("%s %d, transaction %s. Then: app confirm-payment %d", Currency, made.AmountMinor/100, ref, made.ID))
	}
	return err
}

// Confirm accepts a payment and extends the business. For the operator only.
func (s *Service) Confirm(ctx context.Context, paymentID int64) (store.Provider, error) {
	return s.decide(ctx, paymentID, Confirmed)
}

// Reject refuses a payment that never arrived; the owner can try again. For
// the operator only.
func (s *Service) Reject(ctx context.Context, paymentID int64) (store.Provider, error) {
	return s.decide(ctx, paymentID, Rejected)
}

func (s *Service) decide(ctx context.Context, paymentID int64, status string) (p store.Provider, err error) {
	err = pgx.BeginFunc(ctx, s.DB, func(tx pgx.Tx) error {
		q, now := store.New(tx), s.Clock.Now()
		pay, err := q.GetSubscriptionPayment(ctx, paymentID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrDecided
		}
		if err != nil {
			return err
		}
		if p, err = q.LockProvider(ctx, pay.ProviderID); err != nil {
			return err
		}
		n, err := q.DecideSubscriptionPayment(ctx, store.DecideSubscriptionPaymentParams{ID: pay.ID, ProviderID: p.ID, Status: status, DecidedAt: now})
		if err != nil {
			return err
		}
		if n == 0 {
			return ErrDecided
		}
		before := map[string]any{"plan": p.Plan, "open_until": p.OpenUntil}
		if status == Confirmed {
			until := extend(p.OpenUntil, pay.CreatedAt, now, int(pay.Months))
			p.Plan, p.OpenUntil = Paid, &until
			if err := q.SetProviderPlan(ctx, store.SetProviderPlanParams{ID: p.ID, Plan: p.Plan, OpenUntil: until}); err != nil {
				return err
			}
		}
		return booking.AuditTx(ctx, q, p.ID, booking.System, "subscription."+status, "subscription_payment", pay.ID, before,
			map[string]any{"plan": p.Plan, "open_until": p.OpenUntil})
	})
	return p, err
}

// extend adds months after the last day, so paying early loses nothing. A
// page that had closed before the owner paid starts again from now: nobody
// pays for the time it was closed.
func extend(until *time.Time, paid, now time.Time, months int) time.Time {
	from := now
	if until != nil && paid.Before(until.Add(Grace)) {
		from = *until
	}
	return from.AddDate(0, months, 0)
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
