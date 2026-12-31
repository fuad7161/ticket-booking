-- Business owners' accounts and sessions. Used only by internal/auth (and
-- internal/business to attach the business).

-- name: CreateAccount :one
INSERT INTO accounts (email, password_hash, confirmed_at) VALUES (@email, @password_hash, sqlc.narg(confirmed_at)) RETURNING *;

-- name: GetAccountByEmail :one
SELECT * FROM accounts WHERE email = @email;

-- name: GetAccount :one
SELECT * FROM accounts WHERE id = @id;

-- name: LockAccount :one
SELECT * FROM accounts WHERE id = @id FOR UPDATE;

-- name: SetAccountPassword :exec
UPDATE accounts SET password_hash = @password_hash, updated_at = now() WHERE id = @id;

-- name: SetAccountEmail :exec
UPDATE accounts SET email = @email, updated_at = now() WHERE id = @id;

-- name: SetAccountProfile :exec
UPDATE accounts SET name = @name, phone = @phone, updated_at = now() WHERE id = @id;

-- name: CountSessions :one
SELECT count(*) FROM sessions WHERE account_id = @account_id AND expires_at > @now;

-- name: SetAccountProvider :exec
UPDATE accounts SET provider_id = @provider_id::bigint, updated_at = now() WHERE id = @id;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, account_id, expires_at) VALUES (@token_hash, @account_id, @expires_at);

-- name: GetSessionAccount :one
-- open_provider_id is the business this browser has open; NULL: the first one.
SELECT sqlc.embed(accounts), sessions.expires_at, sessions.provider_id AS open_provider_id
FROM sessions JOIN accounts ON accounts.id = sessions.account_id
WHERE sessions.token_hash = @token_hash AND sessions.expires_at > @now;

-- name: ExtendSession :exec
UPDATE sessions SET expires_at = @expires_at WHERE token_hash = @token_hash;

-- name: DeleteSession :exec
DELETE FROM sessions WHERE token_hash = @token_hash;

-- name: DeleteOtherSessions :exec
-- After a password change: every other device is logged out. An empty
-- keep_hash logs out all of them.
DELETE FROM sessions WHERE account_id = @account_id AND token_hash <> @keep_hash;

-- name: DeleteExpiredSessions :exec
DELETE FROM sessions WHERE expires_at <= @now;

-- name: GetAccountByProvider :one
SELECT a.* FROM accounts a WHERE a.provider_id = @provider_id::bigint
   OR a.id = (SELECT p.account_id FROM providers p WHERE p.id = @provider_id::bigint);

-- name: ConfirmAccount :exec
UPDATE accounts SET confirmed_at = coalesce(confirmed_at, @at::timestamptz), updated_at = now() WHERE id = @id;

-- name: SetAccountDisabled :exec
UPDATE accounts SET disabled_at = sqlc.narg(disabled_at)::timestamptz, updated_at = now() WHERE id = @id;

-- name: SetProviderArchived :exec
UPDATE providers SET archived_at = sqlc.narg(archived_at)::timestamptz, updated_at = now() WHERE id = @id;

-- name: CreateAccountToken :exec
INSERT INTO account_tokens (token_hash, account_id, kind, email, expires_at, created_at)
VALUES (@token_hash, @account_id, @kind, @email, @expires_at, @created_at);

-- name: GetAccountToken :one
SELECT * FROM account_tokens WHERE token_hash = @token_hash AND kind = @kind AND used_at IS NULL AND expires_at > @now;

-- name: UseAccountTokens :exec
-- A used link, and every older link of its kind, stops working.
UPDATE account_tokens SET used_at = @now::timestamptz WHERE account_id = @account_id AND kind = @kind AND used_at IS NULL;

-- name: ListAccountTokenTimes :many
SELECT created_at FROM account_tokens WHERE account_id = @account_id AND kind = @kind AND created_at > @since ORDER BY created_at DESC;

-- name: DeleteOldAccountTokens :exec
DELETE FROM account_tokens WHERE created_at < @before AND expires_at < @before;

-- name: ListAccountsForAdmin :many
-- For the operator's command line.
SELECT a.email, a.name, a.phone, a.created_at, a.confirmed_at, a.disabled_at, coalesce(p.plan, '')::text AS plan, p.open_until, coalesce(p.name, '')::text AS business, coalesce(p.slug, '')::text AS slug,
       (SELECT count(*) FROM bookings b WHERE b.provider_id = p.id) AS bookings
FROM accounts a LEFT JOIN providers p ON p.account_id = a.id OR p.id = a.provider_id ORDER BY a.id, p.id;

-- name: LockEmailBudget :exec
SELECT pg_advisory_xact_lock(727002);

-- name: CountEmails :one
-- Emails that used the quota. One being sent now counts too.
SELECT count(*) FILTER (WHERE created_at > @day_start::timestamptz) AS today, count(*) AS month
FROM email_log WHERE status IN ('sending', 'sent') AND created_at > @month_start::timestamptz;

-- name: InsertEmailLog :one
INSERT INTO email_log (to_hash, kind, priority, status, created_at) VALUES (@to_hash, @kind, @priority, @status, @created_at) RETURNING id;

-- name: SetEmailStatus :exec
UPDATE email_log SET status = @status WHERE id = @id;

-- name: CountSkippedEmails :one
SELECT count(*) FROM email_log WHERE status = 'skipped_budget' AND created_at > @since;

-- name: DeleteOldEmailLog :exec
DELETE FROM email_log WHERE created_at < @before;
