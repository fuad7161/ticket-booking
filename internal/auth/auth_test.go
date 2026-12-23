package auth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"golang.org/x/crypto/bcrypt"

	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
)

func newService(t *testing.T) (*Service, *clock.Fake) {
	t.Helper()
	t.Parallel()
	clk := clock.NewFake(time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC))
	s, err := New(dbtest.New(t), clk, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	return s, clk
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("got error %v, want %v", got, want)
	}
}

func TestSignUpAndLogIn(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	token, err := s.SignUp(ctx, " Karim@Example.com ", "correct horse")
	if err != nil {
		t.Fatal(err)
	}
	a, _, err := s.Account(ctx, token)
	if err != nil || a.Email != "karim@example.com" {
		t.Fatalf("account %+v, %v", a, err)
	}
	if strings.Contains(a.PasswordHash, "correct") {
		t.Error("password stored in the clear")
	}
	_, err = s.SignUp(ctx, "KARIM@example.com", "another pass")
	wantErr(t, err, ErrEmailTaken)

	second, err := s.LogIn(ctx, "karim@EXAMPLE.com", "correct horse")
	if err != nil || second == token {
		t.Fatalf("log in: %q, %v", second, err)
	}
	for _, c := range [][2]string{{"karim@example.com", "wrong horse"}, {"nobody@example.com", "correct horse"}, {"nobody@example.com", "no such account"}, {"junk", "x"}} {
		_, err := s.LogIn(ctx, c[0], c[1])
		wantErr(t, err, ErrBadLogin)
	}

	if err := s.LogOut(ctx, token); err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Account(ctx, token)
	wantErr(t, err, ErrNoSession)
	if _, _, err := s.Account(ctx, second); err != nil {
		t.Error("logging out one device logged out another:", err)
	}
	_, _, err = s.Account(ctx, "garbage")
	wantErr(t, err, ErrNoSession)
}

func TestSignUpInput(t *testing.T) {
	s, _ := newService(t)
	for _, c := range []struct {
		email, password string
		want            error
	}{
		{"", "long enough", ErrInvalidEmail},
		{"karim", "long enough", ErrInvalidEmail},
		{"karim@localhost", "long enough", ErrInvalidEmail},
		{"Karim <karim@example.com>", "long enough", ErrInvalidEmail},
		{"a@example.com", "short", ErrShortPassword},
		{"a@example.com", strings.Repeat("x", 73), ErrLongPassword},
		{"a@example.com", "পাসওয়ার্ড", nil},
	} {
		_, err := s.SignUp(context.Background(), c.email, c.password)
		if !errors.Is(err, c.want) {
			t.Errorf("SignUp(%q, %q) = %v, want %v", c.email, c.password, err, c.want)
		}
	}
}

func TestSessionLifetime(t *testing.T) {
	s, clk := newService(t)
	ctx := context.Background()
	token, err := s.SignUp(ctx, "a@example.com", "long enough")
	if err != nil {
		t.Fatal(err)
	}
	clk.Advance(20 * 24 * time.Hour)
	if _, renewed, err := s.Account(ctx, token); err != nil || !renewed {
		t.Fatalf("renewed %v, %v", renewed, err)
	}
	if _, renewed, _ := s.Account(ctx, token); renewed {
		t.Error("renewed twice in a row")
	}
	clk.Advance(20 * 24 * time.Hour)
	if _, _, err := s.Account(ctx, token); err != nil {
		t.Fatal("a session in use expired:", err)
	}
	clk.Advance(SessionLength + time.Second)
	_, _, err = s.Account(ctx, token)
	wantErr(t, err, ErrNoSession)
}

func TestChangeAndResetPassword(t *testing.T) {
	s, _ := newService(t)
	ctx := context.Background()
	here, err := s.SignUp(ctx, "a@example.com", "first pass")
	if err != nil {
		t.Fatal(err)
	}
	there, err := s.LogIn(ctx, "a@example.com", "first pass")
	if err != nil {
		t.Fatal(err)
	}
	a, _, _ := s.Account(ctx, here)
	wantErr(t, s.ChangePassword(ctx, a.ID, here, "wrong", "second pass"), ErrBadLogin)
	wantErr(t, s.ChangePassword(ctx, a.ID, here, "first pass", "short"), ErrShortPassword)
	if err := s.ChangePassword(ctx, a.ID, here, "first pass", "second pass"); err != nil {
		t.Fatal(err)
	}
	if _, _, err := s.Account(ctx, here); err != nil {
		t.Error("this device was logged out:", err)
	}
	_, _, err = s.Account(ctx, there)
	wantErr(t, err, ErrNoSession)

	next, err := s.ResetPassword(ctx, "A@example.com")
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.Account(ctx, here)
	wantErr(t, err, ErrNoSession)
	_, err = s.LogIn(ctx, "a@example.com", "second pass")
	wantErr(t, err, ErrBadLogin)
	if _, err := s.LogIn(ctx, "a@example.com", next); err != nil {
		t.Error(err)
	}
	if _, err := s.ResetPassword(ctx, "nobody@example.com"); err == nil {
		t.Error("reset an account that doesn't exist")
	}
}
