-- +goose Up
-- A business can have several people or places that get booked (barbers,
-- turfs, rooms). Each is a resource: it does one thing at a time, which the
-- busy_blocks exclusion constraint already enforces per resource.
--
-- Existing data keeps working: every service is linked to every resource its
-- business has (until now, exactly one).
--
-- An older binary still serving can book, move and cancel as before. Only its
-- daily slot roll-forward fails (its ON CONFLICT target is gone) until the
-- new binary runs, which rolls forward on start.

ALTER TABLE resources ADD COLUMN archived_at timestamptz;

-- Who or what can do a service. Settings, not history: rows may be deleted.
CREATE TABLE service_resources (
    provider_id bigint NOT NULL REFERENCES providers (id),
    service_id  bigint NOT NULL,
    resource_id bigint NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (service_id, resource_id),
    FOREIGN KEY (service_id, provider_id) REFERENCES services (id, provider_id),
    FOREIGN KEY (resource_id, provider_id) REFERENCES resources (id, provider_id)
);
CREATE INDEX service_resources_resource_idx ON service_resources (resource_id);

INSERT INTO service_resources (provider_id, service_id, resource_id)
SELECT s.provider_id, s.id, r.id
FROM services s JOIN resources r ON r.provider_id = s.provider_id;

-- Hours of one person or place. NULL: everyone who does the service.
ALTER TABLE availability_rules ADD COLUMN resource_id bigint;
ALTER TABLE availability_rules ADD FOREIGN KEY (resource_id, provider_id) REFERENCES resources (id, provider_id);

-- Each person or place has its own slot at a start time.
ALTER TABLE slots ADD CONSTRAINT slots_service_resource_start_key UNIQUE (service_id, resource_id, start_time);
ALTER TABLE slots DROP CONSTRAINT slots_service_id_start_time_key;
CREATE INDEX slots_service_start_idx ON slots (service_id, start_time);

-- +goose Down
-- Fails on purpose if two people already share a start time: that data does
-- not fit the old schema.
DROP INDEX slots_service_start_idx;
ALTER TABLE slots ADD CONSTRAINT slots_service_id_start_time_key UNIQUE (service_id, start_time);
ALTER TABLE slots DROP CONSTRAINT slots_service_resource_start_key;
ALTER TABLE availability_rules DROP COLUMN resource_id;
DROP TABLE service_resources;
ALTER TABLE resources DROP COLUMN archived_at;
