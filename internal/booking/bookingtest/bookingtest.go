// Package bookingtest has shared helpers for tests that touch the booking
// tables: a provider fixture with services and slots, and the invariant
// check every engine test runs (CLAUDE.md "Testing").
package bookingtest

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/booking"
	"bookingapp/internal/store"
)

// TokenKey is a fixed engine token key for tests.
var TokenKey = []byte("test-token-key-0123456789abcdefghijklmnop")

// AssertInvariants fails the test if any engine invariant is broken
// (booked_count, busy blocks, audit entries). See booking.CheckInvariants.
func AssertInvariants(t testing.TB, db *pgxpool.Pool) {
	t.Helper()
	problems, err := booking.CheckInvariants(context.Background(), db)
	if err != nil {
		t.Fatalf("invariants: %v", err)
	}
	for _, p := range problems {
		t.Errorf("invariant broken: %s", p)
	}
}

// Provider is a provider with its first resource (see Person for more).
type Provider struct {
	DB       *pgxpool.Pool
	Q        *store.Queries
	Provider store.Provider
	Resource store.Resource
}

var seq atomic.Int64

// NewProvider creates a provider (Asia/Dhaka, BDT) and its resource.
func NewProvider(t testing.TB, db *pgxpool.Pool) Provider {
	t.Helper()
	ctx := context.Background()
	q := store.New(db)
	n := seq.Add(1)
	p, err := q.CreateProvider(ctx, store.CreateProviderParams{
		Slug:     fmt.Sprintf("provider-%d", n), // unique: each test has its own schema
		Name:     fmt.Sprintf("Provider %d", n),
		Timezone: "Asia/Dhaka",
		Currency: "BDT",
		Phone:    "+8801700000000",
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	r, err := q.CreateResource(ctx, store.CreateResourceParams{ProviderID: p.ID, Name: p.Name})
	if err != nil {
		t.Fatalf("create resource: %v", err)
	}
	return Provider{DB: db, Q: q, Provider: p, Resource: r}
}

// Appointment returns service settings for the appointment preset
// (PLAN.md §2): 1 spot, 1 per booking, holds time only once booked.
func Appointment(name string, duration time.Duration) store.CreateServiceParams {
	price := int64(30000)
	return store.CreateServiceParams{
		Name: name, DurationMinutes: int32(duration / time.Minute), PriceMinor: &price,
		Capacity: 1, MaxPerBooking: 1, ReservesTime: false,
		MinNoticeMinutes: 120, MaxAdvanceDays: 60, CancelCutoffMinutes: 1440, Preset: "appointment",
	}
}

// Ticket returns service settings for the ticket preset: 20 spots, up to 5
// per booking, holds time as soon as the session exists.
func Ticket(name string, duration time.Duration) store.CreateServiceParams {
	return store.CreateServiceParams{
		Name: name, DurationMinutes: int32(duration / time.Minute),
		Capacity: 20, MaxPerBooking: 5, ReservesTime: true,
		MinNoticeMinutes: 120, MaxAdvanceDays: 60, CancelCutoffMinutes: 1440, Preset: "ticket",
	}
}

// Service creates a service for the provider.
func (p Provider) Service(t testing.TB, s store.CreateServiceParams) store.Service {
	t.Helper()
	s.ProviderID = p.Provider.ID
	svc, err := p.Q.CreateService(context.Background(), s)
	if err != nil {
		t.Fatalf("create service: %v", err)
	}
	p.Link(t, svc, p.Resource)
	return svc
}

// Link says who or what else does the service.
func (p Provider) Link(t testing.TB, svc store.Service, resources ...store.Resource) {
	t.Helper()
	for _, r := range resources {
		if err := p.Q.LinkServiceResource(context.Background(), store.LinkServiceResourceParams{
			ProviderID: p.Provider.ID, ServiceID: svc.ID, ResourceID: r.ID,
		}); err != nil {
			t.Fatalf("link service: %v", err)
		}
	}
}

// Person adds another person or place to the provider.
func (p Provider) Person(t testing.TB, name string) store.Resource {
	t.Helper()
	r, err := p.Q.CreateResource(context.Background(), store.CreateResourceParams{ProviderID: p.Provider.ID, Name: name})
	if err != nil {
		t.Fatalf("create resource: %v", err)
	}
	return r
}

// Slot creates a slot for the provider's first resource (see SlotFor).
func (p Provider) Slot(t testing.TB, svc store.Service, start time.Time) store.Slot {
	t.Helper()
	return p.SlotFor(t, svc, p.Resource, start)
}

// SlotFor creates an open manual slot with the service's settings. Like the
// generator, a slot of a service that reserves time gets its busy block
// right away when the time is free.
func (p Provider) SlotFor(t testing.TB, svc store.Service, r store.Resource, start time.Time) store.Slot {
	t.Helper()
	ctx := context.Background()
	end := start.Add(time.Duration(svc.DurationMinutes) * time.Minute)
	var slot store.Slot
	err := pgx.BeginFunc(ctx, p.DB, func(tx pgx.Tx) error {
		q := store.New(tx)
		if err := booking.LockResourceTx(ctx, q, p.Provider.ID, r.ID); err != nil {
			return err
		}
		var err error
		slot, err = q.InsertSlot(ctx, store.InsertSlotParams{
			ProviderID: p.Provider.ID, ServiceID: svc.ID, ResourceID: r.ID,
			StartTime: start.UTC(), EndTime: end.UTC(),
			BusyUntil: end.Add(time.Duration(svc.BufferAfterMinutes) * time.Minute).UTC(),
			Capacity:  svc.Capacity, ReservesTime: svc.ReservesTime, Origin: "manual",
		})
		if err != nil {
			return fmt.Errorf("insert slot: %w", err)
		}
		if svc.ReservesTime {
			if err := booking.ReserveSlotTx(ctx, tx, slot); err != nil {
				return fmt.Errorf("reserve slot: %w", err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("create slot: %v", err)
	}
	return slot
}

// GetSlot re-reads a slot.
func (p Provider) GetSlot(t testing.TB, id int64) store.Slot {
	t.Helper()
	s, err := p.Q.GetSlot(context.Background(), store.GetSlotParams{ID: id, ProviderID: p.Provider.ID})
	if err != nil {
		t.Fatalf("get slot %d: %v", id, err)
	}
	return s
}

// HasBlock reports whether the slot currently holds a busy block.
func (p Provider) HasBlock(t testing.TB, slotID int64) bool {
	t.Helper()
	has, err := p.Q.SlotHasBusyBlock(context.Background(), store.SlotHasBusyBlockParams{SlotID: slotID, ProviderID: p.Provider.ID})
	if err != nil {
		t.Fatalf("has block: %v", err)
	}
	return has
}

// Count runs a SELECT count(*) style query and returns the number.
func Count(t testing.TB, db *pgxpool.Pool, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}
