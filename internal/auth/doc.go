// Package auth handles provider accounts: sign up, log in, sessions,
// email verification and password reset.
//
// Reset and verification emails are the only emails v1 sends, and they go
// through the email budget guard in package notify (PLAN.md §6, rules 16–19).
//
// Milestone: M4.
package auth
