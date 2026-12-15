package booking

import (
	"context"
	"fmt"

	"bookingapp/internal/store"
)

// invariantChecks are queries that must return no rows. Each row is one
// problem. They run across all providers: this is a system check, used by
// every engine test and (M6) by the nightly job that alerts on a mismatch.
var invariantChecks = []struct{ name, sql string }{
	{"booked_count matches active bookings", `
		SELECT format('slot %s: booked_count=%s, active bookings=%s', s.id, s.booked_count, COALESCE(sum(b.quantity), 0))
		FROM slots s
		LEFT JOIN bookings b ON b.slot_id = s.id AND b.status <> 'cancelled'
		GROUP BY s.id
		HAVING s.booked_count <> COALESCE(sum(b.quantity), 0)`},
	{"no overlapping busy blocks", `
		SELECT format('busy blocks %s and %s overlap on resource %s', a.id, b.id, a.resource_id)
		FROM busy_blocks a
		JOIN busy_blocks b ON b.resource_id = a.resource_id AND b.id > a.id AND b.during && a.during`},
	{"booked slots hold their time", `
		SELECT format('slot %s has bookings but no busy block', s.id)
		FROM slots s
		WHERE s.booked_count > 0
		  AND NOT EXISTS (SELECT 1 FROM busy_blocks bb WHERE bb.slot_id = s.id)`},
	{"slot busy blocks match the slot", `
		SELECT format('busy block %s does not match slot %s', bb.id, s.id)
		FROM busy_blocks bb
		JOIN slots s ON s.id = bb.slot_id
		WHERE bb.during <> tstzrange(s.start_time, s.busy_until, '[)')
		   OR bb.resource_id <> s.resource_id OR bb.provider_id <> s.provider_id`},
	{"empty slots don't hold time (unless they reserve it)", `
		SELECT format('slot %s is empty but still blocks time', s.id)
		FROM slots s
		JOIN busy_blocks bb ON bb.slot_id = s.id
		WHERE s.booked_count = 0 AND NOT (s.reserves_time AND s.status = 'open')`},
	{"every booking has an audit entry", `
		SELECT format('booking %s has no booking.create audit entry', b.id)
		FROM bookings b
		WHERE NOT EXISTS (
			SELECT 1 FROM audit_log a
			WHERE a.entity = 'booking' AND a.entity_id = b.id AND a.action = 'booking.create')`},
}

// CheckInvariants returns every broken invariant (empty when all is well).
func CheckInvariants(ctx context.Context, db store.DBTX) ([]string, error) {
	var problems []string
	for _, c := range invariantChecks {
		rows, err := db.Query(ctx, c.sql)
		if err != nil {
			return nil, fmt.Errorf("invariant %q: %w", c.name, err)
		}
		for rows.Next() {
			var p string
			if err := rows.Scan(&p); err != nil {
				rows.Close()
				return nil, err
			}
			problems = append(problems, c.name+": "+p)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, err
		}
	}
	return problems, nil
}
