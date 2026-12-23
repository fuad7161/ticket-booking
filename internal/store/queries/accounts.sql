-- Business owners' accounts and sessions. Used only by internal/auth (and
-- internal/business to attach the business).

-- name: CreateAccount :one
INSERT INTO accounts (email, password_hash) VALUES (@email, @password_hash) RETURNING *;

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

-- name: SetAccountProvider :exec
UPDATE accounts SET provider_id = @provider_id::bigint, updated_at = now() WHERE id = @id;

-- name: CreateSession :exec
INSERT INTO sessions (token_hash, account_id, expires_at) VALUES (@token_hash, @account_id, @expires_at);

-- name: GetSessionAccount :one
SELECT sqlc.embed(accounts), sessions.expires_at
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
