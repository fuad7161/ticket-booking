-- +goose Up
-- Core schema for the booking engine. See PLAN.md §5 (entities) and §6 (rules).
--
-- Conventions:
--   * Every table carries provider_id. Child tables reference their parent
--     with a composite (id, provider_id) foreign key, so the database itself
--     refuses rows that mix two providers' data.
--   * Times are timestamptz and stored in UTC.
--   * Services, slots and bookings are never hard-deleted (archived/closed/
--     cancelled instead). Customer personal data is anonymized, not deleted.

CREATE TABLE providers (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    slug        text        NOT NULL UNIQUE CHECK (slug ~ '^[a-z0-9][a-z0-9-]{1,48}[a-z0-9]$'),
    name        text        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    timezone    text        NOT NULL, -- IANA name such as Asia/Dhaka, validated in Go
    currency    char(3)     NOT NULL CHECK (currency ~ '^[A-Z]{3}$'),
    phone       text        NOT NULL CHECK (phone ~ '^\+[1-9][0-9]{6,14}$'), -- E.164
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    archived_at timestamptz
);

-- A resource is the thing that can only be in one place at a time: a person,
-- chair or room. v1 has exactly one per provider (the provider themselves).
CREATE TABLE resources (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id bigint      NOT NULL REFERENCES providers (id),
    name        text        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (id, provider_id)
);
CREATE INDEX resources_provider_idx ON resources (provider_id);

CREATE TABLE services (
    id                    bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id           bigint      NOT NULL REFERENCES providers (id),
    name                  text        NOT NULL CHECK (length(btrim(name)) BETWEEN 1 AND 100),
    description           text        NOT NULL DEFAULT '' CHECK (length(description) <= 2000),
    price_minor           bigint      CHECK (price_minor >= 0), -- NULL: no price shown ("Free")
    duration_minutes      int         NOT NULL CHECK (duration_minutes BETWEEN 5 AND 1440),
    buffer_after_minutes  int         NOT NULL DEFAULT 0 CHECK (buffer_after_minutes BETWEEN 0 AND 240),
    capacity              int         NOT NULL CHECK (capacity BETWEEN 1 AND 10000),
    max_per_booking       int         NOT NULL CHECK (max_per_booking >= 1),
    reserves_time         boolean     NOT NULL, -- true: slots block the calendar as soon as they exist
    min_notice_minutes    int         NOT NULL DEFAULT 120 CHECK (min_notice_minutes >= 0),
    max_advance_days      int         NOT NULL DEFAULT 60 CHECK (max_advance_days BETWEEN 1 AND 365),
    cancel_cutoff_minutes int         NOT NULL DEFAULT 1440 CHECK (cancel_cutoff_minutes >= 0),
    preset                text        NOT NULL CHECK (preset IN ('appointment', 'ticket')), -- UI only; the engine never reads it
    created_at            timestamptz NOT NULL DEFAULT now(),
    updated_at            timestamptz NOT NULL DEFAULT now(),
    archived_at           timestamptz,
    CHECK (max_per_booking <= capacity),
    UNIQUE (id, provider_id)
);
CREATE INDEX services_provider_idx ON services (provider_id);

-- Open hours: repeating local wall-clock windows. Times are minutes from
-- local midnight in the provider's timezone. A start time is offered every
-- interval_minutes (NULL: every service duration) while start + duration
-- still fits before end_minute. A weekly class is a window exactly one
-- duration long. Rules are settings, not history: they may be deleted.
CREATE TABLE availability_rules (
    id               bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id      bigint      NOT NULL REFERENCES providers (id),
    service_id       bigint      NOT NULL,
    weekday          smallint    NOT NULL CHECK (weekday BETWEEN 0 AND 6), -- 0 = Sunday, as Go's time.Weekday
    start_minute     smallint    NOT NULL CHECK (start_minute BETWEEN 0 AND 1439),
    end_minute       smallint    NOT NULL CHECK (end_minute BETWEEN 1 AND 1440),
    interval_minutes int         CHECK (interval_minutes BETWEEN 5 AND 1440),
    valid_from       date,       -- local dates, inclusive; NULL: no limit
    valid_until      date,
    created_at       timestamptz NOT NULL DEFAULT now(),
    CHECK (end_minute > start_minute),
    CHECK (valid_from IS NULL OR valid_until IS NULL OR valid_until >= valid_from),
    FOREIGN KEY (service_id, provider_id) REFERENCES services (id, provider_id)
);
CREATE INDEX availability_rules_service_idx ON availability_rules (service_id);

-- One bookable start time. Settings that decide how a slot behaves are copied
-- onto it when it is created, so later service edits only affect new slots.
CREATE TABLE slots (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id   bigint      NOT NULL REFERENCES providers (id),
    service_id    bigint      NOT NULL,
    resource_id   bigint      NOT NULL,
    start_time    timestamptz NOT NULL,
    end_time      timestamptz NOT NULL,
    busy_until    timestamptz NOT NULL, -- end_time + buffer: the resource is busy for [start_time, busy_until)
    capacity      int         NOT NULL CHECK (capacity >= 1),
    booked_count  int         NOT NULL DEFAULT 0,
    reserves_time boolean     NOT NULL,
    status        text        NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'closed', 'cancelled')),
    origin        text        NOT NULL CHECK (origin IN ('rule', 'manual')),
    cancel_reason text,
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT slots_booked_count_check CHECK (booked_count BETWEEN 0 AND capacity),
    CHECK (end_time > start_time),
    CHECK (busy_until >= end_time),
    UNIQUE (service_id, start_time),
    UNIQUE (id, provider_id),
    UNIQUE (id, resource_id),
    FOREIGN KEY (service_id, provider_id) REFERENCES services (id, provider_id),
    FOREIGN KEY (resource_id, provider_id) REFERENCES resources (id, provider_id)
);
CREATE INDEX slots_resource_start_idx ON slots (resource_id, start_time);
CREATE INDEX slots_provider_start_idx ON slots (provider_id, start_time);

-- Time a resource is occupied: a slot that has bookings (or reserves time),
-- or time off. The exclusion constraint is the last line of defence against
-- double-booking a person: no two blocks of one resource may overlap.
CREATE TABLE busy_blocks (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id bigint      NOT NULL REFERENCES providers (id),
    resource_id bigint      NOT NULL,
    during      tstzrange   NOT NULL,
    kind        text        NOT NULL CHECK (kind IN ('slot', 'time_off')),
    slot_id     bigint      UNIQUE,
    note        text        NOT NULL DEFAULT '',
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (NOT isempty(during) AND NOT lower_inf(during) AND NOT upper_inf(during)
           AND lower_inc(during) AND NOT upper_inc(during)),
    CHECK ((kind = 'slot') = (slot_id IS NOT NULL)),
    FOREIGN KEY (resource_id, provider_id) REFERENCES resources (id, provider_id),
    FOREIGN KEY (slot_id, resource_id) REFERENCES slots (id, resource_id),
    CONSTRAINT busy_blocks_no_overlap EXCLUDE USING gist (resource_id WITH =, during WITH &&)
);

-- Customers have no account. They are identified per provider by phone.
CREATE TABLE customers (
    id            bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id   bigint      NOT NULL REFERENCES providers (id),
    name          text        NOT NULL CHECK (length(name) <= 100),
    phone         text        CHECK (phone ~ '^\+[1-9][0-9]{6,14}$'), -- E.164; NULL only once anonymized
    email         text,       -- optional, unused in v1
    created_at    timestamptz NOT NULL DEFAULT now(),
    updated_at    timestamptz NOT NULL DEFAULT now(),
    anonymized_at timestamptz,
    CHECK (anonymized_at IS NOT NULL OR phone IS NOT NULL),
    UNIQUE (provider_id, phone),
    UNIQUE (id, provider_id)
);

CREATE TABLE bookings (
    id                bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id       bigint      NOT NULL REFERENCES providers (id),
    slot_id           bigint      NOT NULL,
    customer_id       bigint      NOT NULL,
    quantity          int         NOT NULL CHECK (quantity > 0),
    status            text        NOT NULL DEFAULT 'confirmed'
                                  CHECK (status IN ('confirmed', 'cancelled', 'attended', 'no_show')),
    code              text        NOT NULL CHECK (code ~ '^[2-9A-HJ-NP-Z]{8}$'), -- no 0/O/1/I
    manage_token_hash bytea       NOT NULL UNIQUE CHECK (length(manage_token_hash) = 32),
    idempotency_key   text        NOT NULL CHECK (length(idempotency_key) BETWEEN 16 AND 100),
    -- Snapshots: later service edits must not rewrite history.
    service_name      text        NOT NULL,
    price_minor       bigint,
    currency          char(3)     NOT NULL,
    created_via       text        NOT NULL CHECK (created_via IN ('online', 'provider')),
    cancelled_by      text        CHECK (cancelled_by IN ('customer', 'provider')),
    cancel_reason     text        NOT NULL DEFAULT '' CHECK (length(cancel_reason) <= 500),
    cancelled_at      timestamptz,
    status_changed_at timestamptz NOT NULL DEFAULT now(),
    created_at        timestamptz NOT NULL DEFAULT now(),
    updated_at        timestamptz NOT NULL DEFAULT now(),
    CHECK ((status = 'cancelled') = (cancelled_at IS NOT NULL AND cancelled_by IS NOT NULL)),
    UNIQUE (provider_id, code),
    UNIQUE (provider_id, idempotency_key),
    UNIQUE (id, provider_id),
    FOREIGN KEY (slot_id, provider_id) REFERENCES slots (id, provider_id),
    FOREIGN KEY (customer_id, provider_id) REFERENCES customers (id, provider_id)
);
CREATE INDEX bookings_slot_idx ON bookings (slot_id);
CREATE INDEX bookings_customer_idx ON bookings (customer_id);

CREATE TABLE audit_log (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id bigint      NOT NULL REFERENCES providers (id),
    actor_kind  text        NOT NULL CHECK (actor_kind IN ('customer', 'provider', 'system')),
    actor_id    bigint,
    action      text        NOT NULL,
    entity      text        NOT NULL,
    entity_id   bigint      NOT NULL,
    before      jsonb,
    after       jsonb,
    created_at  timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX audit_log_provider_idx ON audit_log (provider_id, created_at);
CREATE INDEX audit_log_entity_idx ON audit_log (entity, entity_id);

-- In-site inbox. recipient 'provider': the provider's bell. recipient
-- 'customer': the timeline on one booking's page.
CREATE TABLE notifications (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id bigint      NOT NULL REFERENCES providers (id),
    recipient   text        NOT NULL CHECK (recipient IN ('provider', 'customer')),
    booking_id  bigint,
    kind        text        NOT NULL CHECK (kind IN ('new_booking', 'cancelled', 'rescheduled', 'reminder', 'message')),
    message     text        NOT NULL DEFAULT '',
    read_at     timestamptz,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (recipient = 'provider' OR booking_id IS NOT NULL),
    FOREIGN KEY (booking_id, provider_id) REFERENCES bookings (id, provider_id)
);
CREATE INDEX notifications_provider_unread_idx ON notifications (provider_id, created_at)
    WHERE recipient = 'provider' AND read_at IS NULL;
CREATE INDEX notifications_booking_idx ON notifications (booking_id);

CREATE TABLE push_subscriptions (
    id          bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    provider_id bigint      NOT NULL REFERENCES providers (id),
    recipient   text        NOT NULL CHECK (recipient IN ('provider', 'customer')),
    booking_id  bigint,
    endpoint    text        NOT NULL UNIQUE,
    p256dh      text        NOT NULL,
    auth        text        NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    CHECK (recipient = 'provider' OR booking_id IS NOT NULL),
    FOREIGN KEY (booking_id, provider_id) REFERENCES bookings (id, provider_id)
);
CREATE INDEX push_subscriptions_provider_idx ON push_subscriptions (provider_id);

-- +goose Down
DROP TABLE push_subscriptions;
DROP TABLE notifications;
DROP TABLE audit_log;
DROP TABLE bookings;
DROP TABLE customers;
DROP TABLE busy_blocks;
DROP TABLE slots;
DROP TABLE availability_rules;
DROP TABLE services;
DROP TABLE resources;
DROP TABLE providers;
