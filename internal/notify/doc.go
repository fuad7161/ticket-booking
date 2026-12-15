// Package notify delivers notifications without per-message cost:
// the in-site inbox (provider bell, customer booking page), optional web
// push, and the budgeted Mailer for provider account emails only.
//
// Every email goes through EmailBudget (daily/monthly limits, 20% reserved
// for critical emails). Never add an email per booking or per customer.
//
// Spec: PLAN.md §4 (stack) and §6 (Email budget). Milestones: M4, M5.
package notify
