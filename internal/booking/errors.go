package booking

import (
	"errors"
	"fmt"
)

// Typed errors. The HTTP layer maps them to the friendly messages in
// PLAN.md §7; they are never shown to users as-is. Use errors.Is.
var (
	ErrNotFound = errors.New("booking: not found")

	// Create / Reschedule.
	ErrSlotUnavailable  = errors.New("booking: this time is not offered")            // closed, cancelled, ended or archived service
	ErrSlotFull         = errors.New("booking: no spots left")                       // booked_count == capacity
	ErrTooFewSpots      = errors.New("booking: fewer spots left than asked for")     // see *TooFewSpotsError
	ErrTimeTaken        = errors.New("booking: the provider is busy at this time")   // busy block overlap
	ErrTooMany          = errors.New("booking: more than the maximum per booking")   // quantity > max_per_booking
	ErrTooLate          = errors.New("booking: online booking for this time closed") // inside min_notice
	ErrTooEarly         = errors.New("booking: online booking not open yet")         // beyond max_advance
	ErrDifferentService = errors.New("booking: can only move to a time of the same service")
	ErrSameSlot         = errors.New("booking: already booked at this time")
	ErrTooManyUpcoming  = errors.New("booking: this phone number has too many upcoming bookings")
	ErrPhoneBlocked     = errors.New("booking: online booking is off for this phone number")

	// Cancel / attendance.
	ErrCancelClosed      = errors.New("booking: online cancellation closed") // customer, after the cut-off
	ErrAlreadyStarted    = errors.New("booking: already started")
	ErrNotStarted        = errors.New("booking: has not started yet")          // no-show before start
	ErrCheckInNotOpen    = errors.New("booking: check-in opens 1 hour before") // attended too early
	ErrCorrectionClosed  = errors.New("booking: too late to correct")          // more than 7 days after start
	ErrNotAllowed        = errors.New("booking: not allowed for this person")
	ErrInvalidTransition = errors.New("booking: invalid status change") // see *TransitionError
	ErrHasBookings       = errors.New("booking: this time has bookings")
	ErrSlotCancelled     = errors.New("booking: this time is already cancelled")
)

// TooFewSpotsError says how many spots are left ("Only 3 spots left. Want
// to book 3?"). errors.Is(err, ErrTooFewSpots) is true.
type TooFewSpotsError struct{ Left int }

func (e *TooFewSpotsError) Error() string {
	return fmt.Sprintf("booking: only %d spots left", e.Left)
}
func (e *TooFewSpotsError) Is(target error) bool { return target == ErrTooFewSpots }

// TransitionError is a status change the state machine does not allow
// ("This booking is already cancelled."). errors.Is(err, ErrInvalidTransition)
// is true.
type TransitionError struct{ From, To Status }

func (e *TransitionError) Error() string {
	return fmt.Sprintf("booking: cannot change status from %s to %s", e.From, e.To)
}
func (e *TransitionError) Is(target error) bool { return target == ErrInvalidTransition }

// InputError is invalid input that the HTTP layer should have caught first
// (a missing name, a phone number that isn't E.164). Field names the input.
type InputError struct{ Field, Problem string }

func (e *InputError) Error() string { return "booking: invalid " + e.Field + ": " + e.Problem }
