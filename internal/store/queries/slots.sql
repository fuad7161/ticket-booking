-- Slots and busy blocks. Only internal/booking changes booked_count and
-- busy_blocks; internal/schedule creates, refreshes and closes empty slots.

-- name: InsertSlot :one
-- Returns no row (pgx.ErrNoRows) when the service already has a slot at
-- that start time, whatever its status: regeneration never duplicates or
-- resurrects a cancelled slot.
INSERT INTO slots (
    provider_id, service_id, resource_id, start_time, end_time, busy_until,
    capacity, reserves_time, origin
) VALUES (
    @provider_id, @service_id, @resource_id, @start_time, @end_time, @busy_until,
    @capacity, @reserves_time, @origin
)
ON CONFLICT (service_id, start_time) DO NOTHING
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

-- name: RefreshEmptySlot :exec
-- Generator: apply current service settings to an empty slot and (re)open it.
UPDATE slots
SET end_time = @end_time, busy_until = @busy_until, capacity = @capacity,
    reserves_time = @reserves_time, status = 'open', updated_at = now()
WHERE id = @id AND provider_id = @provider_id AND booked_count = 0;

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
