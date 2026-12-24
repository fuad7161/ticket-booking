package booking

import (
	"time"

	"bookingapp/internal/store"
)

// Status is a booking's place in the state machine (PLAN.md §6).
type Status string

const (
	StatusConfirmed Status = "confirmed"
	StatusCancelled Status = "cancelled"
	StatusAttended  Status = "attended"
	StatusNoShow    Status = "no_show"
)

// Via records who created a booking.
type Via string

const (
	ViaOnline   Via = "online"   // the customer, on the public page
	ViaProvider Via = "provider" // the provider: phone call or walk-in
)

// ActorKind is who performed an action, for rules and the audit log.
type ActorKind string

const (
	ActorCustomer ActorKind = "customer"
	ActorProvider ActorKind = "provider"
	ActorSystem   ActorKind = "system"
)

// Actor performs an engine action. ID is optional (for example the provider
// account in M4); it is only recorded in the audit log.
type Actor struct {
	Kind ActorKind
	ID   *int64
}

var (
	Customer = Actor{Kind: ActorCustomer}
	Provider = Actor{Kind: ActorProvider}
	System   = Actor{Kind: ActorSystem}
)

// Booking is a booking as callers see it: the booking row plus the slot's
// times and the customer's contact details.
type Booking struct {
	ID            int64
	ProviderID    int64
	SlotID        int64
	ServiceID     int64
	CustomerID    int64
	ResourceID    int64 // the person or place that is booked
	ResourceName  string
	Quantity      int
	Status        Status
	Code          string
	ServiceName   string // snapshot taken when booked
	PriceMinor    *int64 // snapshot; nil means no price shown
	Currency      string
	Via           Via
	Start, End    time.Time // UTC
	CustomerName  string
	CustomerPhone string // E.164; empty once anonymized
	CancelledBy   ActorKind
	CancelReason  string
	CancelledAt   *time.Time
	CreatedAt     time.Time
	RemindedAt    *time.Time // when the provider last sent a reminder
}

func bookingFromRow(r store.GetBookingDetailRow) Booking {
	b := Booking{
		ID:           r.ID,
		ProviderID:   r.ProviderID,
		SlotID:       r.SlotID,
		ServiceID:    r.ServiceID,
		CustomerID:   r.CustomerID,
		ResourceID:   r.ResourceID,
		ResourceName: r.ResourceName,
		Quantity:     int(r.Quantity),
		Status:       Status(r.Status),
		Code:         r.Code,
		ServiceName:  r.ServiceName,
		PriceMinor:   r.PriceMinor,
		Currency:     r.Currency,
		Via:          Via(r.CreatedVia),
		Start:        r.StartTime.UTC(),
		End:          r.EndTime.UTC(),
		CustomerName: r.CustomerName,
		CancelReason: r.CancelReason,
		CancelledAt:  r.CancelledAt,
		CreatedAt:    r.CreatedAt,
		RemindedAt:   r.RemindedAt,
	}
	if r.CustomerPhone != nil {
		b.CustomerPhone = *r.CustomerPhone
	}
	if r.CancelledBy != nil {
		b.CancelledBy = ActorKind(*r.CancelledBy)
	}
	return b
}

// CustomerInput is who is booking. Phone must already be normalized to
// E.164 (the HTTP layer parses local formats with the provider's country).
type CustomerInput struct {
	Name  string
	Phone string
}

// CreateInput is everything Create needs.
type CreateInput struct {
	ProviderID int64
	SlotID     int64
	// AnyResource books the slot's start time with whoever is free, not
	// just the slot's own person or place.
	AnyResource    bool
	Customer       CustomerInput
	Quantity       int
	IdempotencyKey string // generated when the form renders; 16–100 chars
	Via            Via
	Actor          Actor // optional: defaults to Customer (online) or Provider
}

// Created is the result of Create.
type Created struct {
	Booking Booking
	// ManageToken is the secret for the customer's manage link. Only its
	// hash is stored. A retry with the same idempotency key returns the
	// same token, so a lost response can always be recovered.
	ManageToken string
	// Replayed is true when the idempotency key had already been used and
	// the existing booking was returned instead of creating a new one.
	Replayed bool
}
