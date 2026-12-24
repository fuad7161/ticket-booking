-- Slots and busy blocks. Only internal/booking changes booked_count and
-- busy_blocks; internal/schedule creates, refreshes and closes empty slots.

-- name: InsertSlot :one
-- Returns no row (pgx.ErrNoRows) when the service already has a slot at
-- that start time for that person or place, whatever its status: regeneration never duplicates or
-- resurrects a cancelled slot.
INSERT INTO slots (
    provider_id, service_id, resource_id, start_time, end_time, busy_until,
    capacity, reserves_time, origin
) VALUES (
    @provider_id, @service_id, @resource_id, @start_time, @end_time, @busy_until,
    @capacity, @reserves_time, @origin
)
ON CONFLICT (service_id, resource_id, start_time) DO NOTHING
RETURNING *;

-- name: GetSlot :one
SELECT * FROM slots WHERE id = @id AND provider_id = @provider_id;

-- name: LockSlots :many
-- Always ascending ID order, after the resource lock (PLAN.md §6 rule 1).
SELECT * FROM slots
WHERE provider_id = @provider_id AND id = ANY(@ids::bigint[])
ORDER BY id
FOR UPDATE;

-- name: LockFutureRuleSlots :many
-- Generator: the service's future rule-made slots, locked in ID order, with
-- whether each one currently holds a busy block.
SELECT sqlc.embed(slots), (bb.id IS NOT NULL)::boolean AS has_block
FROM slots
LEFT JOIN busy_blocks bb ON bb.slot_id = slots.id
WHERE slots.provider_id = @provider_id
  AND slots.service_id = @service_id
  AND slots.origin = 'rule'
  AND slots.start_time > @after
ORDER BY slots.id
FOR UPDATE OF slots;

-- name: AddBookedCount :one
-- The CHECK constraint refuses anything below 0 or above capacity.
UPDATE slots
SET booked_count = booked_count + @delta, updated_at = now()
WHERE id = @id AND provider_id = @provider_id
RETURNING booked_count;

-- name: SetSlotStatus :exec
UPDATE slots
SET status = @status, cancel_reason = sqlc.narg(cancel_reason), updated_at = now()
WHERE id = @id AND provider_id = @provider_id;

-- name: SlotHasBusyBlock :one
SELECT EXISTS (
    SELECT 1 FROM busy_blocks WHERE slot_id = @slot_id::bigint AND provider_id = @provider_id
)::boolean;

-- name: InsertSlotBusyBlock :exec
-- The busy_blocks_no_overlap exclusion constraint rejects overlaps (23P01).
INSERT INTO busy_blocks (provider_id, resource_id, during, kind, slot_id)
VALUES (@provider_id, @resource_id, tstzrange(@start_time::timestamptz, @end_time::timestamptz, '[)'), 'slot', @slot_id::bigint);

-- name: DeleteSlotBusyBlock :execrows
DELETE FROM busy_blocks WHERE slot_id = @slot_id::bigint AND provider_id = @provider_id;

-- name: InsertTimeOff :one
INSERT INTO busy_blocks (provider_id, resource_id, during, kind, note)
VALUES (@provider_id, @resource_id, tstzrange(@start_time::timestamptz, @end_time::timestamptz, '[)'), 'time_off', @note)
RETURNING id;

-- name: ListOpenSlots :many
-- Public pages: the service's open slots starting in (after, until] whose
-- time is not taken by anything else (another booked slot, a class, time
-- off). Full slots are included; the caller decides whether to show them.
-- ignore_slot_id: a block to look past, because the booking being moved is
-- the only one holding it.
SELECT s.id, s.resource_id, s.start_time, s.end_time, s.capacity, s.booked_count
FROM slots s
JOIN service_resources sr ON sr.service_id = s.service_id AND sr.resource_id = s.resource_id
JOIN resources r ON r.id = s.resource_id AND r.archived_at IS NULL
WHERE s.provider_id = @provider_id
  AND s.service_id = @service_id
  AND s.status = 'open'
  AND s.start_time > @after
  AND s.start_time <= @until
  AND NOT EXISTS (
      SELECT 1 FROM busy_blocks bb
      WHERE bb.provider_id = s.provider_id
        AND bb.resource_id = s.resource_id
        AND bb.during && tstzrange(s.start_time, s.busy_until, '[)')
        AND bb.slot_id IS DISTINCT FROM s.id
        AND (sqlc.narg(ignore_slot_id)::bigint IS NULL
             OR bb.slot_id IS DISTINCT FROM sqlc.narg(ignore_slot_id)::bigint)
  )
ORDER BY s.start_time, s.resource_id;

-- name: ListSameTimeSlots :many
-- "Any available": the open slots of everyone who does the service at the
-- same start time as slot_id. Whoever has the fewest bookings that local day
-- comes first, so work is shared fairly.
SELECT s.id
FROM slots ref
JOIN providers p ON p.id = ref.provider_id
JOIN slots s ON s.provider_id = ref.provider_id AND s.service_id = ref.service_id AND s.start_time = ref.start_time
JOIN service_resources sr ON sr.service_id = s.service_id AND sr.resource_id = s.resource_id
JOIN resources r ON r.id = s.resource_id AND r.archived_at IS NULL
WHERE ref.id = @slot_id AND ref.provider_id = @provider_id AND s.status = 'open'
ORDER BY (
    SELECT count(*) FROM slots d
    JOIN bookings b ON b.slot_id = d.id AND b.status <> 'cancelled'
    WHERE d.resource_id = s.resource_id
      AND d.start_time BETWEEN ref.start_time - interval '1 day' AND ref.start_time + interval '1 day'
      AND (d.start_time AT TIME ZONE p.timezone)::date = (ref.start_time AT TIME ZONE p.timezone)::date
), s.resource_id;

-- name: InsertRuleSlots :many
-- Generator: many slots in one trip to the database. resource_ids, starts,
-- ends and busy_untils are parallel lists. A start time already in use is skipped (see InsertSlot).
INSERT INTO slots (
    provider_id, service_id, resource_id, start_time, end_time, busy_until,
    capacity, reserves_time, origin
)
SELECT @provider_id::bigint, @service_id::bigint, unnest(@resource_ids::bigint[]), unnest(@starts::timestamptz[]),
       unnest(@ends::timestamptz[]), unnest(@busy_untils::timestamptz[]),
       @capacity::int, @reserves_time::boolean, 'rule'
ON CONFLICT (service_id, resource_id, start_time) DO NOTHING
RETURNING id;

-- name: RefreshEmptySlots :exec
-- Generator: apply the current service settings to empty slots and open them.
UPDATE slots
SET end_time = start_time + (@duration_minutes::int) * interval '1 minute',
    busy_until = start_time + (@busy_minutes::int) * interval '1 minute',
    capacity = @capacity, reserves_time = @reserves_time, status = 'open', updated_at = now()
WHERE provider_id = @provider_id AND id = ANY(@ids::bigint[]) AND booked_count = 0;

-- name: CloseEmptySlots :exec
UPDATE slots SET status = 'closed', updated_at = now()
WHERE provider_id = @provider_id AND id = ANY(@ids::bigint[]) AND booked_count = 0;

-- name: InsertSlotBusyBlocks :execrows
-- Overlaps with busy time are skipped (busy_blocks_no_overlap), not errors.
INSERT INTO busy_blocks (provider_id, resource_id, during, kind, slot_id)
SELECT s.provider_id, s.resource_id, tstzrange(s.start_time, s.busy_until, '[)'), 'slot', s.id
FROM slots s
WHERE s.provider_id = @provider_id AND s.id = ANY(@ids::bigint[])
ORDER BY s.start_time
ON CONFLICT DO NOTHING;

-- name: DeleteSlotBusyBlocks :exec
DELETE FROM busy_blocks WHERE provider_id = @provider_id AND slot_id = ANY(@ids::bigint[]);

-- name: ReleaseEmptyBlocksIn :exec
-- Time off wins over sessions nobody has booked.
DELETE FROM busy_blocks bb USING slots s
WHERE s.id = bb.slot_id AND s.booked_count = 0
  AND bb.provider_id = @provider_id AND bb.resource_id = ANY(@resource_ids::bigint[])
  AND bb.during && tstzrange(@start_time::timestamptz, @end_time::timestamptz, '[)');

-- name: ListBookedSlotsIn :many
SELECT s.id FROM busy_blocks bb JOIN slots s ON s.id = bb.slot_id
WHERE bb.provider_id = @provider_id AND bb.resource_id = ANY(@resource_ids::bigint[]) AND s.booked_count > 0
  AND bb.during && tstzrange(@start_time::timestamptz, @end_time::timestamptz, '[)')
ORDER BY s.start_time;

-- name: ListUnblockedSessionsIn :many
-- Open sessions that should hold their time but don't, because of time off.
SELECT s.id FROM slots s
WHERE s.provider_id = @provider_id AND s.resource_id = @resource_id
  AND s.reserves_time AND s.status = 'open' AND s.start_time > @now
  AND s.start_time < @end_time AND s.busy_until > @start_time
  AND NOT EXISTS (SELECT 1 FROM busy_blocks bb WHERE bb.slot_id = s.id)
ORDER BY s.start_time;

-- name: GetTimeOff :one
SELECT resource_id, lower(during)::timestamptz AS start_time, upper(during)::timestamptz AS end_time, note
FROM busy_blocks WHERE id = @id AND provider_id = @provider_id AND kind = 'time_off';

-- name: DeleteTimeOff :execrows
DELETE FROM busy_blocks WHERE id = @id AND provider_id = @provider_id AND kind = 'time_off';

-- name: ListTimeOff :many
SELECT bb.id, bb.resource_id, r.name AS resource_name, lower(bb.during)::timestamptz AS start_time,
       upper(bb.during)::timestamptz AS end_time, bb.note
FROM busy_blocks bb JOIN resources r ON r.id = bb.resource_id
WHERE bb.provider_id = @provider_id AND bb.kind = 'time_off' AND upper(bb.during) > @now::timestamptz
ORDER BY lower(bb.during), bb.id;

-- name: ListOneOffSlots :many
SELECT s.id, s.start_time, s.booked_count, s.capacity, r.name AS resource_name
FROM slots s JOIN resources r ON r.id = s.resource_id
WHERE s.provider_id = @provider_id AND s.service_id = @service_id AND s.origin = 'manual'
  AND s.status = 'open' AND s.start_time > @now
ORDER BY s.start_time, s.id;

-- name: CountUpcomingBookings :many
-- Future confirmed bookings per service and person, for warnings.
SELECT s.service_id, s.resource_id, count(*) AS bookings
FROM bookings b JOIN slots s ON s.id = b.slot_id AND s.provider_id = b.provider_id
WHERE b.provider_id = @provider_id AND b.status = 'confirmed' AND s.start_time > @now
GROUP BY s.service_id, s.resource_id;

-- name: ListBookedRuleSlots :many
SELECT id, service_id, resource_id, start_time FROM slots
WHERE provider_id = @provider_id AND origin = 'rule' AND booked_count > 0 AND start_time > @after
ORDER BY start_time, id;

-- name: ListServicesWithTimes :many
-- Services that have at least one future time customers could see.
SELECT DISTINCT service_id FROM slots
WHERE provider_id = @provider_id AND status = 'open' AND start_time > @now;

-- name: ListBookedSlotsStarting :many
-- Slots with bookings that start in [from, to), for cancelling a day.
SELECT id FROM slots
WHERE provider_id = @provider_id AND resource_id = ANY(@resource_ids::bigint[]) AND booked_count > 0
  AND start_time >= @from_time AND start_time < @to_time
ORDER BY id;

-- name: ListBlocksIn :many
SELECT lower(during)::timestamptz AS start_time, upper(during)::timestamptz AS end_time FROM busy_blocks
WHERE provider_id = @provider_id AND resource_id = @resource_id
  AND during && tstzrange(@start_time::timestamptz, @end_time::timestamptz, '[)')
ORDER BY lower(during);
