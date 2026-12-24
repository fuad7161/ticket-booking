-- Web push addresses. A booking's customer or the business's owner asked for them.

-- name: SavePushSubscription :exec
INSERT INTO push_subscriptions (provider_id, recipient, booking_id, endpoint, p256dh, auth)
VALUES (@provider_id, @recipient, @booking_id, @endpoint, @p256dh, @auth)
ON CONFLICT (endpoint, provider_id, recipient, (coalesce(booking_id, 0)))
DO UPDATE SET p256dh = EXCLUDED.p256dh, auth = EXCLUDED.auth;

-- name: ListProviderPush :many
SELECT * FROM push_subscriptions WHERE provider_id = @provider_id AND recipient = 'provider' ORDER BY id;

-- name: ListBookingPush :many
SELECT * FROM push_subscriptions WHERE provider_id = @provider_id AND recipient = 'customer' AND booking_id = @booking_id::bigint ORDER BY id;

-- name: DeletePush :exec
-- One browser stops following one target.
DELETE FROM push_subscriptions
WHERE provider_id = @provider_id AND recipient = @recipient AND endpoint = @endpoint AND booking_id IS NOT DISTINCT FROM sqlc.narg(booking_id)::bigint;

-- name: DeletePushEndpoint :exec
-- The browser's push service says this address is gone, for every target.
DELETE FROM push_subscriptions WHERE endpoint = @endpoint;

-- name: DeleteOldBookingPush :exec
-- System job: nothing more to say about visits long past.
DELETE FROM push_subscriptions p USING bookings b, slots s
WHERE b.id = p.booking_id AND s.id = b.slot_id AND s.end_time < @before;

-- name: DeleteProviderPush :exec
-- The owner's password changed: every browser has to ask again.
DELETE FROM push_subscriptions WHERE provider_id = @provider_id AND recipient = 'provider';
