-- Providers, resources, services and availability rules.
-- Every query is scoped by provider_id (PLAN.md §6 rule 13). The only
-- exceptions are lookups that *find* the provider (by slug) and system jobs
-- that walk all providers (ListActiveProviderIDs).

-- name: CreateProvider :one
INSERT INTO providers (slug, name, timezone, currency, phone, business_type, account_id, plan, open_until)
VALUES (@slug, @name, @timezone, @currency, @phone, coalesce(nullif(@business_type::text, ''), 'other'),
        sqlc.narg(account_id), coalesce(nullif(@plan::text, ''), 'none'), sqlc.narg(open_until))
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

-- name: ListResources :many
-- Everyone and everything that can be booked, archived ones included.
SELECT * FROM resources WHERE provider_id = @provider_id ORDER BY id;

-- name: LinkServiceResource :exec
-- This person or place does this service.
INSERT INTO service_resources (provider_id, service_id, resource_id)
VALUES (@provider_id, @service_id, @resource_id)
ON CONFLICT DO NOTHING;

-- name: UnlinkServiceResource :execrows
DELETE FROM service_resources
WHERE provider_id = @provider_id AND service_id = @service_id AND resource_id = @resource_id;

-- name: ListServiceResources :many
-- Who or what does this service now.
SELECT r.* FROM resources r
JOIN service_resources sr ON sr.resource_id = r.id AND sr.provider_id = r.provider_id
WHERE r.provider_id = @provider_id AND sr.service_id = @service_id AND r.archived_at IS NULL
ORDER BY r.id;

-- name: ResourceDoesService :one
SELECT EXISTS (
    SELECT 1 FROM service_resources sr
    JOIN resources r ON r.id = sr.resource_id AND r.provider_id = sr.provider_id
    WHERE sr.provider_id = @provider_id AND sr.service_id = @service_id
      AND sr.resource_id = @resource_id AND r.archived_at IS NULL
)::boolean;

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
    interval_minutes, valid_from, valid_until, resource_id
) VALUES (
    @provider_id, @service_id, @weekday, @start_minute, @end_minute,
    @interval_minutes, @valid_from, @valid_until, @resource_id
)
RETURNING *;

-- name: ListServiceRules :many
SELECT * FROM availability_rules
WHERE provider_id = @provider_id AND service_id = @service_id
ORDER BY weekday, start_minute, id;

-- name: DeleteAvailabilityRule :execrows
DELETE FROM availability_rules WHERE id = @id AND provider_id = @provider_id;

-- name: LockProvider :one
-- One settings change at a time per business. NO KEY UPDATE, so bookings
-- (which only reference the provider) are not held up.
SELECT * FROM providers WHERE id = @id FOR NO KEY UPDATE;

-- name: UpdateProvider :one
UPDATE providers
SET name = @name, phone = @phone, timezone = @timezone, currency = @currency, business_type = @business_type, max_upcoming = @max_upcoming,
    about = @about, whatsapp = @whatsapp, email = @email, address = @address, directions = @directions, map_link = @map_link,
    map_lat = @map_lat, map_lng = @map_lng,
    visit_note = @visit_note, website = @website, facebook = @facebook, instagram = @instagram, updated_at = now()
WHERE id = @id
RETURNING *;

-- name: ListServices :many
-- For the owner: active first, then archived.
SELECT * FROM services WHERE provider_id = @provider_id ORDER BY archived_at IS NOT NULL, id;

-- name: UpdateService :one
UPDATE services
SET name = @name, description = @description, price_minor = @price_minor,
    duration_minutes = @duration_minutes, buffer_after_minutes = @buffer_after_minutes,
    capacity = @capacity, max_per_booking = @max_per_booking, reserves_time = @reserves_time,
    min_notice_minutes = @min_notice_minutes, max_advance_days = @max_advance_days,
    cancel_cutoff_minutes = @cancel_cutoff_minutes, preset = @preset, updated_at = now()
WHERE id = @id AND provider_id = @provider_id
RETURNING *;

-- name: SetServiceArchived :execrows
UPDATE services SET archived_at = sqlc.narg(archived_at)::timestamptz, updated_at = now()
WHERE id = @id AND provider_id = @provider_id;

-- name: RenameResource :execrows
UPDATE resources SET name = @name WHERE id = @id AND provider_id = @provider_id;

-- name: SetResourceArchived :execrows
UPDATE resources SET archived_at = sqlc.narg(archived_at)::timestamptz
WHERE id = @id AND provider_id = @provider_id;

-- name: UnlinkServiceResources :exec
DELETE FROM service_resources WHERE provider_id = @provider_id AND service_id = @service_id;

-- name: ListServiceLinks :many
SELECT service_id, resource_id FROM service_resources WHERE provider_id = @provider_id ORDER BY service_id, resource_id;

-- name: DeleteServiceHours :exec
-- The weekly hours of one person or place, or the shared ones (NULL).
DELETE FROM availability_rules
WHERE provider_id = @provider_id AND service_id = @service_id
  AND resource_id IS NOT DISTINCT FROM sqlc.narg(resource_id)::bigint;

-- name: SetRulesOneSession :exec
-- A group service has one session per rule: end = start + duration.
UPDATE availability_rules SET end_minute = start_minute + @duration_minutes::int, interval_minutes = NULL
WHERE provider_id = @provider_id AND service_id = @service_id;

-- name: CountRules :one
SELECT count(*) FROM availability_rules WHERE provider_id = @provider_id;

-- name: ListTakenSlugs :many
-- Which of these links some business has already.
SELECT slug FROM providers WHERE slug = ANY(@slugs::text[]);

-- name: SetShownTogether :exec
UPDATE providers SET shown_together = @shown_together, updated_at = now() WHERE id = @id;

-- name: SetProviderLogo :exec
-- The version of the picture; empty: no logo.
UPDATE providers SET logo = @logo, updated_at = now() WHERE id = @id;

-- name: SaveLogo :exec
INSERT INTO provider_logos (provider_id, content_type, picture) VALUES (@provider_id, @content_type, @picture)
ON CONFLICT (provider_id) DO UPDATE SET content_type = excluded.content_type, picture = excluded.picture, updated_at = now();

-- name: DeleteLogo :exec
DELETE FROM provider_logos WHERE provider_id = @provider_id;

-- name: GetLogo :one
-- Public, found by the link like the business's page.
SELECT p.logo AS version, l.content_type, l.picture
FROM providers p JOIN provider_logos l ON l.provider_id = p.id
WHERE p.slug = @slug AND p.archived_at IS NULL AND p.logo <> '';

-- name: ListPublicServices :many
-- For the sitemap only: what anyone can already see, of every business that
-- has an owner with a confirmed account. Demo businesses have no account.
SELECT sqlc.embed(p), s.id AS service_id, s.updated_at AS service_updated_at
FROM providers p
JOIN accounts a ON a.id = p.account_id
JOIN services s ON s.provider_id = p.id
WHERE p.archived_at IS NULL AND s.archived_at IS NULL
  AND a.confirmed_at IS NOT NULL AND a.disabled_at IS NULL
ORDER BY p.id, s.id
LIMIT 20000; -- each is listed in two languages, and a sitemap holds 50000
