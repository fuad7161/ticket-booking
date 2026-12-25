-- +goose Up
-- Several businesses per owner, each with its own subscription.
--
-- Only additions, so an older binary keeps serving while this runs. A business
-- it creates meanwhile has no account_id and the plan 'none': it is found
-- through accounts.provider_id and never has to pay.
SET LOCAL lock_timeout = '4s';

-- Which of the owner's businesses this browser has open. NULL: the first one,
-- accounts.provider_id.
ALTER TABLE sessions ADD COLUMN provider_id bigint REFERENCES providers (id);

-- plan: none = never pays (demo data), unpaid = an extra business before its
-- first payment, trial and paid = open until open_until.
ALTER TABLE providers
    ADD COLUMN account_id bigint REFERENCES accounts (id),
    ADD COLUMN plan       text NOT NULL DEFAULT 'none' CHECK (plan IN ('none', 'unpaid', 'trial', 'paid')),
    ADD COLUMN open_until timestamptz,
    ADD CONSTRAINT providers_open_until_check CHECK ((plan IN ('trial', 'paid')) = (open_until IS NOT NULL));
CREATE INDEX providers_account_idx ON providers (account_id);

-- Owners who are here already get the same free months, from today.
UPDATE providers p SET account_id = a.id, plan = 'trial', open_until = now() + interval '3 months'
FROM accounts a WHERE a.provider_id = p.id;

-- Money an owner says they sent. The operator checks it and decides.
CREATE TABLE subscription_payments (
    id           bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id  bigint      NOT NULL REFERENCES providers (id),
    months       int         NOT NULL CHECK (months BETWEEN 1 AND 12),
    amount_minor bigint      NOT NULL CHECK (amount_minor > 0),
    currency     char(3)     NOT NULL,
    reference    text        NOT NULL CHECK (reference ~ '^[A-Z0-9]{6,20}$'),
    status       text        NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'confirmed', 'rejected')),
    created_at   timestamptz NOT NULL,
    decided_at   timestamptz,
    CHECK ((status = 'pending') = (decided_at IS NULL))
);
CREATE INDEX subscription_payments_provider_idx ON subscription_payments (provider_id, id);
-- One transaction pays once, and a business has one payment waiting at a time.
CREATE UNIQUE INDEX subscription_payments_reference_key ON subscription_payments (reference) WHERE status <> 'rejected';
CREATE UNIQUE INDEX subscription_payments_pending_key ON subscription_payments (provider_id) WHERE status = 'pending';

-- +goose Down
DROP TABLE subscription_payments;
ALTER TABLE providers DROP CONSTRAINT providers_open_until_check;
ALTER TABLE providers DROP COLUMN open_until, DROP COLUMN plan, DROP COLUMN account_id;
ALTER TABLE sessions DROP COLUMN provider_id;
