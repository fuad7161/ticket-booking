-- Bookings, customers, audit log and notifications. Written only by
-- internal/booking.

-- name: UpsertCustomer :one
-- Customers are identified per provider by phone; the latest name wins.
INSERT INTO customers (provider_id, name, phone)
VALUES (@provider_id, @name, @phone)
ON CONFLICT (provider_id, phone)
DO UPDATE SET name = EXCLUDED.name, updated_at = now()
RETURNING id;

-- name: InsertBooking :one
INSERT INTO bookings (
    provider_id, slot_id, customer_id, quantity, code, manage_token_hash,
    idempotency_key, service_name, price_minor, currency, created_via
) VALUES (
    @provider_id, @slot_id, @customer_id, @quantity, @code, @manage_token_hash,
    @idempotency_key, @service_name, @price_minor, @currency, @created_via
)
RETURNING id;

-- name: GetBookingIDByIdempotencyKey :one
SELECT id FROM bookings
WHERE provider_id = @provider_id AND idempotency_key = @idempotency_key;

-- name: GetBookingIDByCode :one
SELECT id FROM bookings WHERE provider_id = @provider_id AND code = @code;

-- name: GetBookingRefByTokenHash :one
-- The manage token is global and secret: it identifies both the booking and
-- its provider, so this lookup is the one not scoped by provider_id.
SELECT id, provider_id FROM bookings WHERE manage_token_hash = @manage_token_hash;

-- name: GetBookingDetail :one
SELECT
    b.id, b.provider_id, b.slot_id, b.customer_id, b.quantity, b.status, b.code,
    b.service_name, b.price_minor, b.currency, b.created_via, b.cancelled_by,
    b.cancel_reason, b.cancelled_at, b.status_changed_at, b.created_at,
    s.service_id, s.resource_id, r.name AS resource_name, s.start_time, s.end_time,
    c.name AS customer_name, c.phone AS customer_phone
FROM bookings b
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
JOIN resources r ON r.id = s.resource_id AND r.provider_id = s.provider_id
JOIN customers c ON c.id = b.customer_id AND c.provider_id = b.provider_id
WHERE b.id = @id AND b.provider_id = @provider_id;

-- name: LockBooking :one
-- Taken after the resource and slot locks.
SELECT * FROM bookings WHERE id = @id AND provider_id = @provider_id FOR UPDATE;

-- name: LockSlotBookings :many
SELECT * FROM bookings
WHERE provider_id = @provider_id AND slot_id = @slot_id AND status = 'confirmed'
ORDER BY id
FOR UPDATE;

-- name: SetBookingStatus :exec
UPDATE bookings
SET status = @status, status_changed_at = @changed_at, updated_at = now()
WHERE id = @id AND provider_id = @provider_id;

-- name: CancelBooking :execrows
UPDATE bookings
SET status = 'cancelled', cancelled_by = @cancelled_by::text, cancel_reason = @cancel_reason,
    cancelled_at = @changed_at::timestamptz, status_changed_at = @changed_at::timestamptz, updated_at = now()
WHERE id = @id AND provider_id = @provider_id AND status = 'confirmed';

-- name: MoveBooking :exec
UPDATE bookings
SET slot_id = @slot_id, updated_at = now()
WHERE id = @id AND provider_id = @provider_id;

-- name: InsertAuditLog :exec
INSERT INTO audit_log (provider_id, actor_kind, actor_id, action, entity, entity_id, before, after)
VALUES (@provider_id, @actor_kind, @actor_id, @action, @entity, @entity_id, @before, @after);

-- name: InsertNotification :exec
INSERT INTO notifications (provider_id, recipient, booking_id, kind, message)
VALUES (@provider_id, @recipient, @booking_id, @kind, @message);

-- name: GetBookingLinkRef :one
-- What is needed to derive a booking's manage token again.
SELECT idempotency_key, manage_token_hash FROM bookings
WHERE id = @id AND provider_id = @provider_id;

-- name: SetManageTokenHash :exec
UPDATE bookings
SET manage_token_hash = @manage_token_hash, updated_at = now()
WHERE id = @id AND provider_id = @provider_id;

-- name: ListCustomerUpdates :many
-- The timeline on the customer's booking page: what the provider did.
SELECT kind, message, created_at FROM notifications
WHERE provider_id = @provider_id AND booking_id = @booking_id::bigint AND recipient = 'customer'
ORDER BY created_at DESC, id DESC;

-- name: ListConfirmedInSlots :many
-- Same columns as GetBookingDetail.
SELECT
    b.id, b.provider_id, b.slot_id, b.customer_id, b.quantity, b.status, b.code,
    b.service_name, b.price_minor, b.currency, b.created_via, b.cancelled_by,
    b.cancel_reason, b.cancelled_at, b.status_changed_at, b.created_at,
    s.service_id, s.resource_id, r.name AS resource_name, s.start_time, s.end_time,
    c.name AS customer_name, c.phone AS customer_phone
FROM bookings b
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
JOIN resources r ON r.id = s.resource_id AND r.provider_id = s.provider_id
JOIN customers c ON c.id = b.customer_id AND c.provider_id = b.provider_id
WHERE b.provider_id = @provider_id AND b.slot_id = ANY(@slot_ids::bigint[]) AND b.status = 'confirmed'
ORDER BY s.start_time, b.id;
