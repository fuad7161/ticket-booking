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
    b.cancel_reason, b.cancelled_at, b.status_changed_at, b.created_at, b.reminded_at,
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
SET slot_id = @slot_id, reminded_at = NULL, updated_at = now() -- a reminder was about the old time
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
    b.cancel_reason, b.cancelled_at, b.status_changed_at, b.created_at, b.reminded_at,
    s.service_id, s.resource_id, r.name AS resource_name, s.start_time, s.end_time,
    c.name AS customer_name, c.phone AS customer_phone
FROM bookings b
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
JOIN resources r ON r.id = s.resource_id AND r.provider_id = s.provider_id
JOIN customers c ON c.id = b.customer_id AND c.provider_id = b.provider_id
WHERE b.provider_id = @provider_id AND b.slot_id = ANY(@slot_ids::bigint[]) AND b.status = 'confirmed'
ORDER BY s.start_time, b.id;

-- name: ListBookingsBetween :many
-- The owner's day or week, cancelled ones included. Same columns as GetBookingDetail.
SELECT
    b.id, b.provider_id, b.slot_id, b.customer_id, b.quantity, b.status, b.code,
    b.service_name, b.price_minor, b.currency, b.created_via, b.cancelled_by,
    b.cancel_reason, b.cancelled_at, b.status_changed_at, b.created_at, b.reminded_at,
    s.service_id, s.resource_id, r.name AS resource_name, s.start_time, s.end_time,
    c.name AS customer_name, c.phone AS customer_phone
FROM bookings b
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
JOIN resources r ON r.id = s.resource_id AND r.provider_id = s.provider_id
JOIN customers c ON c.id = b.customer_id AND c.provider_id = b.provider_id
WHERE b.provider_id = @provider_id AND s.start_time >= @from_time AND s.start_time < @to_time
ORDER BY s.start_time, r.id, b.id;

-- name: SearchBookings :many
-- By name, phone digits or code; an empty pattern matches nothing. Same columns as GetBookingDetail.
SELECT
    b.id, b.provider_id, b.slot_id, b.customer_id, b.quantity, b.status, b.code,
    b.service_name, b.price_minor, b.currency, b.created_via, b.cancelled_by,
    b.cancel_reason, b.cancelled_at, b.status_changed_at, b.created_at, b.reminded_at,
    s.service_id, s.resource_id, r.name AS resource_name, s.start_time, s.end_time,
    c.name AS customer_name, c.phone AS customer_phone
FROM bookings b
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
JOIN resources r ON r.id = s.resource_id AND r.provider_id = s.provider_id
JOIN customers c ON c.id = b.customer_id AND c.provider_id = b.provider_id
WHERE b.provider_id = @provider_id AND (
    (@name_like::text <> '' AND c.name ILIKE @name_like::text)
    OR (@phone_like::text <> '' AND c.phone LIKE @phone_like::text)
    OR b.code = @code::text)
ORDER BY s.start_time DESC, b.id DESC
LIMIT 50;

-- name: ListBookingsForExport :many
-- One page of the export, oldest first. Same columns as GetBookingDetail.
SELECT
    b.id, b.provider_id, b.slot_id, b.customer_id, b.quantity, b.status, b.code,
    b.service_name, b.price_minor, b.currency, b.created_via, b.cancelled_by,
    b.cancel_reason, b.cancelled_at, b.status_changed_at, b.created_at, b.reminded_at,
    s.service_id, s.resource_id, r.name AS resource_name, s.start_time, s.end_time,
    c.name AS customer_name, c.phone AS customer_phone
FROM bookings b
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
JOIN resources r ON r.id = s.resource_id AND r.provider_id = s.provider_id
JOIN customers c ON c.id = b.customer_id AND c.provider_id = b.provider_id
WHERE b.provider_id = @provider_id AND b.id > @after_id
ORDER BY b.id
LIMIT @page_size;

-- name: CountCustomerUpcoming :one
SELECT count(*) FROM bookings b JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
WHERE b.provider_id = @provider_id AND b.customer_id = @customer_id AND b.status = 'confirmed' AND s.end_time > @now;

-- name: SetBookingReminded :exec
UPDATE bookings SET reminded_at = @reminded_at::timestamptz, updated_at = now()
WHERE id = @id AND provider_id = @provider_id;

-- name: IsPhoneBlocked :one
SELECT EXISTS (SELECT 1 FROM blocked_phones WHERE provider_id = @provider_id AND phone = @phone)::boolean;

-- name: BlockPhone :execrows
INSERT INTO blocked_phones (provider_id, phone) VALUES (@provider_id, @phone) ON CONFLICT DO NOTHING;

-- name: UnblockPhone :execrows
DELETE FROM blocked_phones WHERE provider_id = @provider_id AND phone = @phone;

-- name: LockCustomer :one
SELECT * FROM customers WHERE id = @id AND provider_id = @provider_id FOR UPDATE;

-- name: AnonymizeCustomer :exec
UPDATE customers SET name = 'Deleted customer', phone = NULL, email = NULL, anonymized_at = @at::timestamptz, updated_at = now()
WHERE id = @id AND provider_id = @provider_id;

-- name: ClearCustomerMessages :exec
-- What was written to or about this customer may name them.
UPDATE notifications n SET message = '' FROM bookings b
WHERE b.id = n.booking_id AND b.provider_id = n.provider_id
  AND n.provider_id = @provider_id AND b.customer_id = @customer_id AND n.message <> '';

-- name: ClearCustomerReasons :exec
UPDATE bookings SET cancel_reason = '', updated_at = now()
WHERE provider_id = @provider_id AND customer_id = @customer_id AND cancel_reason <> '';

-- name: ClearCustomerAudit :exec
UPDATE audit_log a SET before = a.before - 'reason', after = a.after - 'reason' FROM bookings b
WHERE a.entity = 'booking' AND a.entity_id = b.id AND a.provider_id = b.provider_id
  AND b.provider_id = @provider_id AND b.customer_id = @customer_id AND (a.before ? 'reason' OR a.after ? 'reason');

-- name: DeleteCustomerPush :exec
DELETE FROM push_subscriptions p USING bookings b
WHERE b.id = p.booking_id AND b.provider_id = p.provider_id AND p.provider_id = @provider_id AND b.customer_id = @customer_id;

-- name: ListInactiveCustomers :many
-- System job: customers of any business whose last visit was long ago.
SELECT c.id, c.provider_id FROM customers c
WHERE c.anonymized_at IS NULL AND c.updated_at < @before
  AND NOT EXISTS (SELECT 1 FROM bookings b JOIN slots s ON s.id = b.slot_id WHERE b.customer_id = c.id AND s.end_time >= @before)
ORDER BY c.id LIMIT 500;

-- name: CountUnreadNews :one
SELECT count(*) FROM notifications WHERE provider_id = @provider_id AND recipient = 'provider' AND read_at IS NULL;

-- name: ListProviderNews :many
SELECT n.id, n.kind, n.read_at, n.created_at, n.booking_id, b.service_name, c.name AS customer_name, s.start_time
FROM notifications n
JOIN bookings b ON b.id = n.booking_id AND b.provider_id = n.provider_id
JOIN customers c ON c.id = b.customer_id AND c.provider_id = b.provider_id
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
WHERE n.provider_id = @provider_id AND n.recipient = 'provider'
ORDER BY n.id DESC LIMIT 50;

-- name: MarkNewsRead :exec
-- Up to the newest one the owner saw, so news arriving meanwhile stays new.
UPDATE notifications SET read_at = @now::timestamptz
WHERE provider_id = @provider_id AND recipient = 'provider' AND read_at IS NULL AND id <= @up_to;

-- name: MarkBookingNewsRead :exec
UPDATE notifications SET read_at = @now::timestamptz
WHERE provider_id = @provider_id AND recipient = 'provider' AND read_at IS NULL AND booking_id = @booking_id::bigint;
