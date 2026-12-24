-- +goose Up
-- Running the day (M5), account email (M4) and abuse limits (M6).
--
-- Only additions, so an older binary keeps serving while this runs.

-- The site may be serving while this runs. Tables are changed in the order the
-- app uses them, so the two can't wait for each other, and this gives up
-- (and is tried again, see db.Migrate) instead of holding up bookings.
SET LOCAL lock_timeout = '4s';

-- confirmed_at: the email address is known to work, or sending email was off
-- when the account was made. Without it the public page stays hidden, so
-- every account that exists now counts as confirmed, and so do ones made by
-- an older version, which doesn't know this column.
ALTER TABLE accounts ADD COLUMN confirmed_at timestamptz DEFAULT now();
ALTER TABLE accounts ADD COLUMN disabled_at timestamptz;

-- How many upcoming bookings one phone number may have (online bookings only).
ALTER TABLE providers ADD COLUMN max_upcoming int NOT NULL DEFAULT 3 CHECK (max_upcoming BETWEEN 1 AND 100);

-- When the owner last sent this customer a reminder from their own phone.
ALTER TABLE bookings ADD COLUMN reminded_at timestamptz;

-- Phone numbers a business doesn't take online bookings from.
CREATE TABLE blocked_phones (
    provider_id bigint      NOT NULL REFERENCES providers (id),
    phone       text        NOT NULL CHECK (phone ~ '^\+[1-9][0-9]{6,14}$'),
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (provider_id, phone)
);

-- One-time links sent by email. Only the hash of the link's secret is kept.
CREATE TABLE account_tokens (
    token_hash bytea       PRIMARY KEY CHECK (length(token_hash) = 32),
    account_id bigint      NOT NULL REFERENCES accounts (id) ON DELETE CASCADE,
    kind       text        NOT NULL CHECK (kind IN ('verify', 'reset', 'change_email')),
    email      text        NOT NULL, -- the address the link was sent to
    expires_at timestamptz NOT NULL,
    used_at    timestamptz,
    created_at timestamptz NOT NULL
);
CREATE INDEX account_tokens_account_idx ON account_tokens (account_id, kind, created_at);

-- Every email, to stay inside the free plan. No address: only its hash.
CREATE TABLE email_log (
    id         bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    to_hash    bytea       NOT NULL,
    kind       text        NOT NULL,
    priority   smallint    NOT NULL CHECK (priority IN (1, 2)),
    status     text        NOT NULL CHECK (status IN ('sending', 'sent', 'failed', 'skipped_budget')),
    created_at timestamptz NOT NULL
);
CREATE INDEX email_log_created_idx ON email_log (created_at);

-- One browser has one push address, but may follow several bookings (and be
-- an owner too), so the address alone can't be unique.
ALTER TABLE push_subscriptions DROP CONSTRAINT push_subscriptions_endpoint_key;
CREATE UNIQUE INDEX push_subscriptions_target_key ON push_subscriptions (endpoint, provider_id, recipient, (coalesce(booking_id, 0)));
CREATE INDEX push_subscriptions_booking_idx ON push_subscriptions (booking_id);

-- The owner's list of news, newest first.
CREATE INDEX notifications_provider_idx ON notifications (provider_id, id) WHERE recipient = 'provider';

-- +goose Down
DROP INDEX notifications_provider_idx;
DROP INDEX push_subscriptions_booking_idx;
DROP INDEX push_subscriptions_target_key;
DELETE FROM push_subscriptions a USING push_subscriptions b WHERE a.endpoint = b.endpoint AND a.id > b.id;
ALTER TABLE push_subscriptions ADD CONSTRAINT push_subscriptions_endpoint_key UNIQUE (endpoint);
DROP TABLE email_log;
DROP TABLE account_tokens;
ALTER TABLE accounts DROP COLUMN disabled_at;
ALTER TABLE accounts DROP COLUMN confirmed_at;
DROP TABLE blocked_phones;
ALTER TABLE providers DROP COLUMN max_upcoming;
ALTER TABLE bookings DROP COLUMN reminded_at;
