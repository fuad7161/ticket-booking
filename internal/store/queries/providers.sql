-- Providers, resources, services and availability rules.
-- Every query is scoped by provider_id (PLAN.md §6 rule 13). The only
-- exceptions are lookups that *find* the provider (by slug) and system jobs
-- that walk all providers (ListActiveProviderIDs).

-- name: CreateProvider :one
INSERT INTO providers (slug, name, timezone, currency, phone)
VALUES (@slug, @name, @timezone, @currency, @phone)
RETURNING *;

-- name: GetProvider :one
SELECT * FROM providers WHERE id = @id;

-- name: GetProviderBySlug :one
SELECT * FROM providers WHERE slug = @slug;

-- name: ListActiveProviderIDs :many
-- System job only (slot roll-forward): every provider that isn't archived.
SELECT id FROM providers WHERE archived_at IS NULL ORDER BY id;

-- name: CreateResource :one
INSERT INTO resources (provider_id, name)
VALUES (@provider_id, @name)
RETURNING *;

-- name: GetDefaultResource :one
-- v1: every provider has exactly one resource (themselves).
SELECT * FROM resources
WHERE provider_id = @provider_id
ORDER BY id
LIMIT 1;

-- name: LockResource :one
-- First lock of every booking transaction (PLAN.md §6 rule 1).
SELECT id FROM resources
WHERE id = @id AND provider_id = @provider_id
FOR UPDATE;

-- name: CreateService :one
INSERT INTO services (
    provider_id, name, description, price_minor, duration_minutes,
    buffer_after_minutes, capacity, max_per_booking, reserves_time,
    min_notice_minutes, max_advance_days, cancel_cutoff_minutes, preset
) VALUES (
    @provider_id, @name, @description, @price_minor, @duration_minutes,
    @buffer_after_minutes, @capacity, @max_per_booking, @reserves_time,
    @min_notice_minutes, @max_advance_days, @cancel_cutoff_minutes, @preset
)
RETURNING *;

-- name: GetService :one
SELECT * FROM services WHERE id = @id AND provider_id = @provider_id;

-- name: ListActiveServices :many
SELECT * FROM services
WHERE provider_id = @provider_id AND archived_at IS NULL
ORDER BY id;

-- name: CreateAvailabilityRule :one
INSERT INTO availability_rules (
    provider_id, service_id, weekday, start_minute, end_minute,
    interval_minutes, valid_from, valid_until
) VALUES (
    @provider_id, @service_id, @weekday, @start_minute, @end_minute,
    @interval_minutes, @valid_from, @valid_until
)
RETURNING *;

-- name: ListServiceRules :many
SELECT * FROM availability_rules
WHERE provider_id = @provider_id AND service_id = @service_id
ORDER BY weekday, start_minute, id;

-- name: DeleteAvailabilityRule :execrows
DELETE FROM availability_rules WHERE id = @id AND provider_id = @provider_id;
