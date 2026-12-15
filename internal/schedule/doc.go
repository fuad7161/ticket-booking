// Package schedule turns availability rules into slots.
//
// It generates slots from local wall-clock times in the provider's timezone
// and stores them in UTC. On DST days it skips times that don't exist and
// uses the first occurrence of repeated times. Generation is idempotent and
// never touches slots that have bookings.
//
// Spec: PLAN.md §2 ("Two presets, one engine") and §6 (Time).
// Milestone: M2.
package schedule
