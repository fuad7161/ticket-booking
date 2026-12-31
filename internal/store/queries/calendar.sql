-- What is offered on which date (day_offs, day_hours), and the owner's month.

-- name: ListProviderRules :many
SELECT * FROM availability_rules
WHERE provider_id = @provider_id
ORDER BY service_id, weekday, start_minute, id;

-- name: ListDayOffs :many
SELECT service_id, resource_id, day, start_minute FROM day_offs
WHERE provider_id = @provider_id AND day BETWEEN @first_day::date AND @last_day::date;

-- name: ListDayHours :many
SELECT service_id, day, start_minute, end_minute FROM day_hours
WHERE provider_id = @provider_id AND day BETWEEN @first_day::date AND @last_day::date;

-- name: ClearDayOffs :exec
-- service_ids and resource_ids are parallel lists. Without start_minute the
-- whole day is cleared, single times included.
DELETE FROM day_offs d
USING (SELECT unnest(@service_ids::bigint[]) AS service_id, unnest(@resource_ids::bigint[]) AS resource_id) x
WHERE d.provider_id = @provider_id AND d.day = @day::date
  AND d.service_id = x.service_id AND d.resource_id = x.resource_id
  AND (sqlc.narg(start_minute)::smallint IS NULL OR d.start_minute = sqlc.narg(start_minute)::smallint);

-- name: InsertDayOffs :exec
-- service_ids, resource_ids and minutes are parallel lists; minute -1: the
-- whole day.
INSERT INTO day_offs (provider_id, service_id, resource_id, day, start_minute)
SELECT @provider_id::bigint, unnest(@service_ids::bigint[]), unnest(@resource_ids::bigint[]), @day::date, nullif(unnest(@minutes::smallint[]), -1)
ON CONFLICT DO NOTHING;

-- name: SetDayHours :exec
INSERT INTO day_hours (provider_id, service_id, day, start_minute, end_minute)
VALUES (@provider_id, @service_id, @day, @start_minute, @end_minute)
ON CONFLICT (service_id, day) DO UPDATE SET start_minute = excluded.start_minute, end_minute = excluded.end_minute;

-- name: DeleteDayHours :exec
DELETE FROM day_hours WHERE provider_id = @provider_id AND service_id = @service_id AND day = @day;

-- name: LockFutureSlots :many
-- Generator: the service's slots starting in (after, before), locked in ID
-- order, with whether each one currently holds a busy block.
SELECT sqlc.embed(slots), (bb.id IS NOT NULL)::boolean AS has_block
FROM slots
LEFT JOIN busy_blocks bb ON bb.slot_id = slots.id
WHERE slots.provider_id = @provider_id
  AND slots.service_id = @service_id
  AND slots.start_time > @after AND slots.start_time < @before
ORDER BY slots.id
FOR UPDATE OF slots;

-- name: SetSlotsStatus :exec
-- Generator: open or close slots and leave everything else as it is, also for
-- slots with bookings: closed only means nobody else can book.
UPDATE slots SET status = @status, updated_at = now()
WHERE provider_id = @provider_id AND id = ANY(@ids::bigint[]) AND status <> 'cancelled';

-- name: CountDayTimes :many
-- The owner's month: per local day, service and person or place.
-- free: times a customer could still take. one_off: one-time sessions still to come.
SELECT s.service_id, s.resource_id, (s.start_time AT TIME ZONE @timezone::text)::date AS day,
       (count(*) FILTER (WHERE s.status = 'open' AND s.booked_count < s.capacity AND s.start_time > @now AND NOT EXISTS (
           SELECT 1 FROM busy_blocks bb
           WHERE bb.provider_id = s.provider_id AND bb.resource_id = s.resource_id
             AND bb.during && tstzrange(s.start_time, s.busy_until, '[)') AND bb.slot_id IS DISTINCT FROM s.id
       )))::int AS free,
       (count(*) FILTER (WHERE s.origin = 'manual' AND s.status <> 'cancelled' AND s.start_time > @now))::int AS one_off,
       (coalesce(sum((SELECT count(*) FROM bookings b WHERE b.slot_id = s.id AND b.status <> 'cancelled')) FILTER (WHERE s.booked_count > 0), 0))::int AS booked
FROM slots s
WHERE s.provider_id = @provider_id AND s.start_time >= @from_time AND s.start_time < @to_time
GROUP BY 1, 2, 3;

-- name: ListDayTimes :many
-- The owner's day: every time that exists, and what else is on at that
-- person or place then.
SELECT s.id, s.service_id, s.resource_id, s.start_time, s.status, s.origin, s.capacity, s.booked_count,
       coalesce((
           SELECT sv.name FROM busy_blocks bb
           JOIN slots o ON o.id = bb.slot_id
           JOIN services sv ON sv.id = o.service_id
           WHERE bb.provider_id = s.provider_id AND bb.resource_id = s.resource_id
             AND bb.during && tstzrange(s.start_time, s.busy_until, '[)') AND bb.slot_id <> s.id
           ORDER BY lower(bb.during) LIMIT 1
       ), '')::text AS taken_by
FROM slots s
WHERE s.provider_id = @provider_id AND s.start_time >= @from_time AND s.start_time < @to_time
ORDER BY s.start_time, s.id;

-- name: ListTimeOffIn :many
SELECT resource_id, lower(during)::timestamptz AS start_time, upper(during)::timestamptz AS end_time FROM busy_blocks
WHERE provider_id = @provider_id AND kind = 'time_off'
  AND during && tstzrange(@from_time::timestamptz, @to_time::timestamptz, '[)');

-- Joining two names of one real place (business.JoinPlaces).

-- name: MoveServiceLinks :exec
INSERT INTO service_resources (provider_id, service_id, resource_id)
SELECT sr.provider_id, sr.service_id, @to_id::bigint FROM service_resources sr WHERE sr.provider_id = @provider_id AND sr.resource_id = @from_id
ON CONFLICT DO NOTHING;

-- name: MoveOwnHours :exec
-- Hours of one place's own go along, for services the other one didn't do.
UPDATE availability_rules a SET resource_id = @to_id::bigint
WHERE a.provider_id = @provider_id AND a.resource_id = @from_id::bigint
  AND NOT EXISTS (SELECT 1 FROM service_resources sr WHERE sr.service_id = a.service_id AND sr.resource_id = @to_id::bigint);

-- name: MoveDayOffs :exec
INSERT INTO day_offs (provider_id, service_id, resource_id, day, start_minute)
SELECT d.provider_id, d.service_id, @to_id::bigint, d.day, d.start_minute FROM day_offs d
WHERE d.provider_id = @provider_id AND d.resource_id = @from_id
  AND NOT EXISTS (SELECT 1 FROM service_resources sr WHERE sr.service_id = d.service_id AND sr.resource_id = @to_id::bigint)
ON CONFLICT DO NOTHING;

-- name: UnlinkResource :exec
DELETE FROM service_resources WHERE provider_id = @provider_id AND resource_id = @resource_id;

-- name: ListUpcomingAt :many
-- Bookings still to come with one person or place, and the same time of the
-- same service with another (0: there is none).
SELECT b.id, coalesce(t.id, 0)::bigint AS other_slot_id
FROM bookings b
JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
LEFT JOIN slots t ON t.service_id = s.service_id AND t.resource_id = @to_id AND t.start_time = s.start_time
WHERE b.provider_id = @provider_id AND s.resource_id = @from_id AND b.status = 'confirmed' AND s.start_time > @now
ORDER BY s.start_time, b.id;
