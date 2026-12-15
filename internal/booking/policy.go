package booking

import "time"

// Pure rules (no database). The engine calls them under its locks; the UI
// may call them to decide which buttons to show.

const (
	// CheckInOpens is how long before the start a booking can be marked attended.
	CheckInOpens = time.Hour
	// CorrectionWindow is how long after the start attended ↔ no-show can be corrected.
	CorrectionWindow = 7 * 24 * time.Hour
)

// CheckWindow applies the online booking window: the start must be at least
// minNotice away (and in the future) and at most maxAdvance away.
func CheckWindow(now, start time.Time, minNotice, maxAdvance time.Duration) error {
	until := start.Sub(now)
	if until <= 0 || until < minNotice {
		return ErrTooLate
	}
	if until > maxAdvance {
		return ErrTooEarly
	}
	return nil
}

// CheckTransition applies the status state machine (PLAN.md §6):
//
//	confirmed → cancelled  customer: until cancelCutoff before start; provider: until start
//	confirmed → attended   provider, from CheckInOpens before start
//	confirmed → no_show    provider, after start
//	attended ↔ no_show     provider, corrections up to CorrectionWindow after start
//
// cancelled is final.
func CheckTransition(from, to Status, by ActorKind, now, start time.Time, cancelCutoff time.Duration) error {
	if from == StatusConfirmed && to == StatusCancelled {
		if !now.Before(start) {
			return ErrAlreadyStarted
		}
		if by == ActorCustomer && start.Sub(now) < cancelCutoff {
			return ErrCancelClosed
		}
		return nil
	}

	if !isAttendanceEdge(from, to) {
		return &TransitionError{From: from, To: to}
	}
	if by == ActorCustomer {
		return ErrNotAllowed
	}
	if to == StatusNoShow && now.Before(start) {
		return ErrNotStarted
	}
	if from == StatusConfirmed {
		if to == StatusAttended && now.Before(start.Add(-CheckInOpens)) {
			return ErrCheckInNotOpen
		}
		return nil
	}
	// A correction between attended and no_show.
	if now.After(start.Add(CorrectionWindow)) {
		return ErrCorrectionClosed
	}
	return nil
}

func isAttendanceEdge(from, to Status) bool {
	switch {
	case from == StatusConfirmed && (to == StatusAttended || to == StatusNoShow):
		return true
	case from == StatusAttended && to == StatusNoShow, from == StatusNoShow && to == StatusAttended:
		return true
	}
	return false
}
