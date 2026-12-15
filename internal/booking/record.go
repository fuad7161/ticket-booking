package booking

import (
	"context"
	"encoding/json"
	"time"

	"bookingapp/internal/store"
)

const (
	recipientProvider = "provider" // the provider's bell
	recipientCustomer = "customer" // the timeline on the customer's booking page
)

// audit writes one audit_log entry (PLAN.md §6: every state change).
// before/after hold no personal data, so anonymizing a customer never needs
// to rewrite the audit log.
func audit(ctx context.Context, q *store.Queries, providerID int64, by Actor, action, entity string, id int64, before, after any) error {
	b, err := jsonOrNil(before)
	if err != nil {
		return err
	}
	a, err := jsonOrNil(after)
	if err != nil {
		return err
	}
	return q.InsertAuditLog(ctx, store.InsertAuditLogParams{
		ProviderID: providerID,
		ActorKind:  string(by.Kind),
		ActorID:    by.ID,
		Action:     action,
		Entity:     entity,
		EntityID:   id,
		Before:     b,
		After:      a,
	})
}

// AuditTx lets internal/schedule record its slot changes in the same
// transaction, with the same format.
func AuditTx(ctx context.Context, q *store.Queries, providerID int64, by Actor, action, entity string, id int64, before, after any) error {
	return audit(ctx, q, providerID, by, action, entity, id, before, after)
}

func jsonOrNil(v any) ([]byte, error) {
	if v == nil {
		return nil, nil
	}
	return json.Marshal(v)
}

type bookingState struct {
	Status   Status    `json:"status"`
	SlotID   int64     `json:"slot_id"`
	Start    time.Time `json:"start"`
	Quantity int       `json:"quantity"`
	Via      Via       `json:"via,omitempty"`
	Reason   string    `json:"reason,omitempty"`
}

func auditState(b Booking) bookingState {
	return bookingState{Status: b.Status, SlotID: b.SlotID, Start: b.Start, Quantity: b.Quantity, Via: b.Via, Reason: b.CancelReason}
}

// notify adds an in-site notification for the booking.
func notify(ctx context.Context, q *store.Queries, providerID int64, recipient string, bookingID int64, kind, message string) error {
	return q.InsertNotification(ctx, store.InsertNotificationParams{
		ProviderID: providerID,
		Recipient:  recipient,
		BookingID:  &bookingID,
		Kind:       kind,
		Message:    message,
	})
}

// notifyOtherSide tells the side that did *not* act: a customer change goes
// to the provider's bell, a provider change to the customer's booking page.
func notifyOtherSide(ctx context.Context, q *store.Queries, b Booking, by Actor, kind, message string) error {
	recipient := recipientCustomer
	if by.Kind == ActorCustomer {
		recipient = recipientProvider
	}
	return notify(ctx, q, b.ProviderID, recipient, b.ID, kind, message)
}
