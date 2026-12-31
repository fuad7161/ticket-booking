-- +goose Up
-- What a business offers on one date, on top of its weekly hours: things
-- switched off, and different hours. Both are settings, not history: rows may
-- be deleted (the audit log keeps what happened).
--
-- An older binary doesn't know these tables. Its daily run would open
-- switched-off times again until the new binary starts, which closes them.
SET LOCAL lock_timeout = '4s';

-- This service isn't offered with this person or place on this local date.
-- start_minute: only the time that starts then; NULL: the whole day.
CREATE TABLE day_offs (
    provider_id  bigint      NOT NULL REFERENCES providers (id),
    service_id   bigint      NOT NULL,
    resource_id  bigint      NOT NULL,
    day          date        NOT NULL,
    start_minute smallint    CHECK (start_minute BETWEEN 0 AND 1439),
    created_at   timestamptz NOT NULL DEFAULT now(),
    FOREIGN KEY (service_id, provider_id) REFERENCES services (id, provider_id),
    FOREIGN KEY (resource_id, provider_id) REFERENCES resources (id, provider_id)
);
CREATE UNIQUE INDEX day_offs_key ON day_offs (service_id, resource_id, day, (coalesce(start_minute, -1)));
CREATE INDEX day_offs_provider_idx ON day_offs (provider_id, day);

-- Hours of a service on one local date, instead of its weekly ones.
CREATE TABLE day_hours (
    provider_id  bigint      NOT NULL REFERENCES providers (id),
    service_id   bigint      NOT NULL,
    day          date        NOT NULL,
    start_minute smallint    NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
    end_minute   smallint    NOT NULL CHECK (end_minute BETWEEN 1 AND 1440),
    created_at   timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service_id, day),
    CHECK (end_minute > start_minute),
    FOREIGN KEY (service_id, provider_id) REFERENCES services (id, provider_id)
);
CREATE INDEX day_hours_provider_idx ON day_hours (provider_id, day);

-- Online booking is open one month ahead, not two. 60 days was the starting
-- value, so services that still have it move along; any other value was
-- chosen by the owner and stays. Bookings already made stay too.
ALTER TABLE services ALTER COLUMN max_advance_days SET DEFAULT 30;
UPDATE services SET max_advance_days = 30, updated_at = now() WHERE max_advance_days = 60;

-- +goose Down
ALTER TABLE services ALTER COLUMN max_advance_days SET DEFAULT 60;
DROP TABLE day_hours;
DROP TABLE day_offs;
