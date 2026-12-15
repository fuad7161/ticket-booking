// Package booking is the booking engine: the only code allowed to create,
// cancel, reschedule or change the status of bookings, and the only code
// that changes slots.booked_count and busy_blocks.
//
// It knows nothing about HTTP or HTML. Every function takes a clock.Clock for
// "now", runs inside one database transaction, and locks the resource row
// before any slot row (always in that order, slots by ascending ID), so
// concurrent bookings and reschedules can never deadlock or overbook.
//
// Spec: PLAN.md §6 (rules, state machine) and §7 (functions, errors).
// Milestone: M2.
package booking
