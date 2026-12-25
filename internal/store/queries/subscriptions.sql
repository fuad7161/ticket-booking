-- Subscriptions: which businesses an owner has, and what they paid.

-- name: ListAccountProviders :many
-- Every business of an owner, the first one first.
SELECT p.* FROM providers p JOIN accounts a ON a.id = @account_id::bigint AND (p.account_id = a.id OR p.id = a.provider_id)
ORDER BY p.id;

-- name: SetSessionProvider :execrows
-- Opens another business in one browser, only when it is the owner's own.
UPDATE sessions s SET provider_id = @provider_id::bigint
WHERE s.token_hash = @token_hash AND EXISTS (
    SELECT 1 FROM providers p JOIN accounts a ON a.id = s.account_id AND (p.account_id = a.id OR p.id = a.provider_id)
    WHERE p.id = @provider_id::bigint
);

-- name: SetProviderPlan :exec
UPDATE providers SET plan = @plan, open_until = @open_until::timestamptz, updated_at = now() WHERE id = @id;

-- name: InsertSubscriptionPayment :one
INSERT INTO subscription_payments (provider_id, months, amount_minor, currency, reference, created_at)
VALUES (@provider_id, @months, @amount_minor, @currency, @reference, @created_at) RETURNING *;

-- name: ListSubscriptionPayments :many
-- One business's payments, newest first.
SELECT * FROM subscription_payments WHERE provider_id = @provider_id ORDER BY id DESC LIMIT 24;

-- name: GetSubscriptionPayment :one
-- For the operator's command line.
SELECT * FROM subscription_payments WHERE id = @id;

-- name: DecideSubscriptionPayment :execrows
UPDATE subscription_payments SET status = @status, decided_at = @decided_at::timestamptz
WHERE id = @id AND provider_id = @provider_id AND status = 'pending';

-- name: ListPendingPayments :many
-- For the operator's command line: what has to be checked, oldest first.
SELECT sp.*, p.name AS business, p.slug, p.phone FROM subscription_payments sp JOIN providers p ON p.id = sp.provider_id
WHERE sp.status = 'pending' ORDER BY sp.id;
