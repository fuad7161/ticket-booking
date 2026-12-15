package booking

import (
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"
)

var t0 = time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC) // a slot start

func TestCheckWindow(t *testing.T) {
	const notice, advance = 2 * time.Hour, 60 * 24 * time.Hour
	tests := []struct {
		name string
		now  time.Time
		want error
	}{
		{"well inside", t0.Add(-24 * time.Hour), nil},
		{"exactly min notice", t0.Add(-notice), nil},
		{"one second inside min notice", t0.Add(-notice + time.Second), ErrTooLate},
		{"at start", t0, ErrTooLate},
		{"after start", t0.Add(time.Minute), ErrTooLate},
		{"exactly max advance", t0.Add(-advance), nil},
		{"beyond max advance", t0.Add(-advance - time.Second), ErrTooEarly},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := CheckWindow(tt.now, t0, notice, advance); !errors.Is(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("zero notice still needs a future start", func(t *testing.T) {
		if err := CheckWindow(t0, t0, 0, advance); !errors.Is(err, ErrTooLate) {
			t.Errorf("got %v, want ErrTooLate", err)
		}
		if err := CheckWindow(t0.Add(-time.Second), t0, 0, advance); err != nil {
			t.Errorf("got %v, want nil", err)
		}
	})
}

func TestCheckTransition(t *testing.T) {
	const cutoff = 24 * time.Hour
	before := func(d time.Duration) time.Time { return t0.Add(-d) }
	after := func(d time.Duration) time.Time { return t0.Add(d) }

	tests := []struct {
		name     string
		from, to Status
		by       ActorKind
		now      time.Time
		want     error
	}{
		// Cancel.
		{"customer cancels before cut-off", StatusConfirmed, StatusCancelled, ActorCustomer, before(25 * time.Hour), nil},
		{"customer cancels exactly at cut-off", StatusConfirmed, StatusCancelled, ActorCustomer, before(cutoff), nil},
		{"customer cancels after cut-off", StatusConfirmed, StatusCancelled, ActorCustomer, before(23 * time.Hour), ErrCancelClosed},
		{"provider cancels after cut-off", StatusConfirmed, StatusCancelled, ActorProvider, before(time.Minute), nil},
		{"system cancels like the provider", StatusConfirmed, StatusCancelled, ActorSystem, before(time.Minute), nil},
		{"provider cancels at start", StatusConfirmed, StatusCancelled, ActorProvider, t0, ErrAlreadyStarted},
		{"customer cancels after start", StatusConfirmed, StatusCancelled, ActorCustomer, after(time.Hour), ErrAlreadyStarted},
		{"cancel twice", StatusCancelled, StatusCancelled, ActorProvider, before(48 * time.Hour), ErrInvalidTransition},
		{"cancel attended", StatusAttended, StatusCancelled, ActorProvider, before(30 * time.Minute), ErrInvalidTransition},
		{"cancel no-show", StatusNoShow, StatusCancelled, ActorProvider, after(time.Hour), ErrInvalidTransition},

		// Check in.
		{"check in 2h early", StatusConfirmed, StatusAttended, ActorProvider, before(2 * time.Hour), ErrCheckInNotOpen},
		{"check in exactly 1h early", StatusConfirmed, StatusAttended, ActorProvider, before(time.Hour), nil},
		{"check in late", StatusConfirmed, StatusAttended, ActorProvider, after(3 * time.Hour), nil},
		{"customer can't check in", StatusConfirmed, StatusAttended, ActorCustomer, t0, ErrNotAllowed},
		{"check in twice", StatusAttended, StatusAttended, ActorProvider, t0, ErrInvalidTransition},
		{"check in cancelled", StatusCancelled, StatusAttended, ActorProvider, t0, ErrInvalidTransition},

		// No-show.
		{"no-show before start", StatusConfirmed, StatusNoShow, ActorProvider, before(time.Minute), ErrNotStarted},
		{"no-show at start", StatusConfirmed, StatusNoShow, ActorProvider, t0, nil},
		{"customer can't mark no-show", StatusConfirmed, StatusNoShow, ActorCustomer, after(time.Hour), ErrNotAllowed},
		{"no-show cancelled", StatusCancelled, StatusNoShow, ActorProvider, after(time.Hour), ErrInvalidTransition},

		// Corrections.
		{"attended → no-show within 7 days", StatusAttended, StatusNoShow, ActorProvider, after(6 * 24 * time.Hour), nil},
		{"no-show → attended within 7 days", StatusNoShow, StatusAttended, ActorProvider, after(7 * 24 * time.Hour), nil},
		{"correction after 7 days", StatusNoShow, StatusAttended, ActorProvider, after(7*24*time.Hour + time.Second), ErrCorrectionClosed},
		{"attended → no-show before start", StatusAttended, StatusNoShow, ActorProvider, before(30 * time.Minute), ErrNotStarted},
		{"no way back to confirmed", StatusAttended, StatusConfirmed, ActorProvider, t0, ErrInvalidTransition},
		{"cancelled is final", StatusCancelled, StatusConfirmed, ActorProvider, before(48 * time.Hour), ErrInvalidTransition},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := CheckTransition(tt.from, tt.to, tt.by, tt.now, t0, cutoff)
			if !errors.Is(got, tt.want) {
				t.Errorf("got %v, want %v", got, tt.want)
			}
		})
	}

	t.Run("cut-off 0 means any time before start", func(t *testing.T) {
		if err := CheckTransition(StatusConfirmed, StatusCancelled, ActorCustomer, before(time.Second), t0, 0); err != nil {
			t.Errorf("got %v", err)
		}
	})
	t.Run("transition error names both statuses", func(t *testing.T) {
		var te *TransitionError
		err := CheckTransition(StatusCancelled, StatusAttended, ActorProvider, t0, t0, 0)
		if !errors.As(err, &te) || te.From != StatusCancelled || te.To != StatusAttended {
			t.Errorf("got %#v", err)
		}
	})
}

func TestNewCode(t *testing.T) {
	re := regexp.MustCompile(`^[2-9A-HJ-NP-Z]{8}$`) // same rule as the bookings.code CHECK
	seen := map[string]bool{}
	for range 2000 {
		c := newCode()
		if !re.MatchString(c) {
			t.Fatalf("bad code %q", c)
		}
		if strings.ContainsAny(c, "0O1I") {
			t.Fatalf("confusable character in %q", c)
		}
		seen[c] = true
	}
	if len(seen) < 1990 {
		t.Errorf("only %d distinct codes out of 2000", len(seen))
	}
}

func TestNormalizeCode(t *testing.T) {
	for in, want := range map[string]string{
		"k7qx3mwd":    "K7QX3MWD",
		"K7QX-3MWD":   "K7QX3MWD",
		" k7qx 3mwd ": "K7QX3MWD",
	} {
		if got := NormalizeCode(in); got != want {
			t.Errorf("NormalizeCode(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestManageToken(t *testing.T) {
	e := &Engine{tokenKey: []byte("0123456789abcdef0123456789abcdef")}
	a := e.manageToken(1, "key-aaaaaaaaaaaaaaaa")
	if a != e.manageToken(1, "key-aaaaaaaaaaaaaaaa") {
		t.Error("same provider and key must give the same token")
	}
	if a == e.manageToken(2, "key-aaaaaaaaaaaaaaaa") || a == e.manageToken(1, "key-bbbbbbbbbbbbbbbb") {
		t.Error("token must depend on provider and key")
	}
	other := &Engine{tokenKey: []byte("fedcba9876543210fedcba9876543210")}
	if a == other.manageToken(1, "key-aaaaaaaaaaaaaaaa") {
		t.Error("token must depend on the secret key")
	}
	if len(a) != 43 || len(hashToken(a)) != 32 {
		t.Errorf("token %q (len %d), hash len %d", a, len(a), len(hashToken(a)))
	}
}

func TestCleanReason(t *testing.T) {
	if got := cleanReason("  sick today \n"); got != "sick today" {
		t.Errorf("got %q", got)
	}
	long := strings.Repeat("é", 600)
	if got := cleanReason(long); len([]rune(got)) != 500 {
		t.Errorf("got %d runes", len([]rune(got)))
	}
}
