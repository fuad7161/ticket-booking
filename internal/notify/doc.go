// Package notify delivers notifications without per-message cost: optional
// web push for owners and customers, and the budgeted email for owners'
// account mail. (The in-site inbox rows are written by internal/booking in
// the booking's own transaction.)
//
// Every real email goes through Budget (daily and monthly limits, 20%
// reserved for critical mail). Never add an email per booking or per customer.
//
// Jobs are inserted in the transaction of the change they announce, so
// nothing is sent for a change that was rolled back.
//
// Spec: PLAN.md §4 (stack) and §6 (Email budget).
package notify
