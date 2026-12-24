package auth

import (
	"encoding/base64"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"
	"golang.org/x/crypto/bcrypt"

	"bookingapp/internal/notify"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/store"
)

type mailEnv struct {
	*Service
	t   *testing.T
	db  *pgxpool.Pool
	clk *clock.Fake
}

func newMailEnv(t *testing.T) mailEnv {
	t.Parallel()
	db := dbtest.New(t)
	clk := clock.NewFake(time.Date(2026, 3, 2, 4, 0, 0, 0, time.UTC))
	s, err := New(db, clk, bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	jobs, err := river.NewClient(riverpgxv5.New(db), &river.Config{})
	if err != nil {
		t.Fatal(err)
	}
	s.UseMail(&notify.Outbox{Jobs: jobs, Key: []byte("key"), Queue: "notify_test"})
	return mailEnv{Service: s, t: t, db: db, clk: clk}
}

// queued returns how many emails of a kind wait, and forgets them.
func (e mailEnv) queued(kind string) (n int) {
	e.t.Helper()
	if err := e.db.QueryRow(e.t.Context(), `WITH d AS (DELETE FROM river_job WHERE args->>'mail' = $1 RETURNING 1) SELECT count(*) FROM d`, kind).Scan(&n); err != nil {
		e.t.Fatal(err)
	}
	return n
}

// link plants a link with a known secret in place of the newest one.
func (e mailEnv) link(kind string) string {
	e.t.Helper()
	b := make([]byte, 32)
	copy(b, e.clk.Now().Format(time.RFC3339Nano)+kind)
	token := base64.RawURLEncoding.EncodeToString(b)
	hash, _ := hashToken(token)
	if tag, err := e.db.Exec(e.t.Context(), `UPDATE account_tokens SET token_hash = $1 WHERE token_hash = (SELECT token_hash FROM account_tokens WHERE kind = $2 ORDER BY created_at DESC LIMIT 1)`, hash, kind); err != nil || tag.RowsAffected() != 1 {
		e.t.Fatalf("no %s link: %v", kind, err)
	}
	return token
}

func (e mailEnv) want(got, want error) {
	e.t.Helper()
	if !errors.Is(got, want) {
		e.t.Fatalf("got %v, want %v", got, want)
	}
}

func (e mailEnv) account(session string) store.Account {
	e.t.Helper()
	a, _, err := e.Account(e.t.Context(), session)
	if err != nil {
		e.t.Fatal(err)
	}
	return a
}

func TestConfirmEmail(t *testing.T) {
	e := newMailEnv(t)
	ctx := t.Context()
	session, err := e.SignUp(ctx, "a@example.com", "long enough")
	e.want(err, nil)
	a := e.account(session)
	if a.ConfirmedAt != nil || e.queued(notify.MailVerify) != 1 {
		t.Fatal("sign-up should wait for a confirmation")
	}
	e.want(e.SendConfirmation(ctx, a.ID), ErrMailSoon)
	first := e.link(notify.MailVerify)
	for range 4 {
		e.clk.Advance(11 * time.Minute)
		e.want(e.SendConfirmation(ctx, a.ID), nil)
	}
	e.clk.Advance(11 * time.Minute)
	e.want(e.SendConfirmation(ctx, a.ID), ErrMailSoon) // 5 a day
	e.want(e.Confirm(ctx, "junk"), ErrBadLink)
	e.want(e.CheckReset(ctx, first), ErrBadLink) // a confirmation can't reset a password
	e.want(e.Confirm(ctx, first), nil)           // an older email's link works too
	e.want(e.Confirm(ctx, first), ErrBadLink)
	if e.account(session).ConfirmedAt == nil {
		t.Error("not confirmed")
	}
	e.queued(notify.MailVerify)
	e.clk.Advance(48 * time.Hour)
	e.want(e.SendConfirmation(ctx, a.ID), nil)
	if e.queued(notify.MailVerify) != 0 {
		t.Error("a confirmed account got another email")
	}
}

func TestResetByEmail(t *testing.T) {
	e := newMailEnv(t)
	ctx := t.Context()
	session, err := e.SignUp(ctx, "a@example.com", "long enough")
	e.want(err, nil)
	e.want(e.RequestReset(ctx, "nobody@example.com"), nil)
	e.want(e.RequestReset(ctx, "A@example.com"), nil)
	e.want(e.RequestReset(ctx, "a@example.com"), nil) // too soon, but nobody can tell
	if n := e.queued(notify.MailReset); n != 1 {
		t.Errorf("%d emails, want 1", n)
	}
	old := e.link(notify.MailReset)
	e.clk.Advance(61 * time.Minute)
	e.want(e.CheckReset(ctx, old), ErrBadLink)
	e.want(e.Reset(ctx, old, "a new password"), ErrBadLink)

	e.want(e.RequestReset(ctx, "a@example.com"), nil)
	link := e.link(notify.MailReset)
	e.want(e.CheckReset(ctx, link), nil)
	e.want(e.Reset(ctx, link, "short"), ErrShortPassword)
	e.want(e.Reset(ctx, link, "a new password"), nil)
	e.want(e.Reset(ctx, link, "another password"), ErrBadLink)
	if _, _, err := e.Account(ctx, session); !errors.Is(err, ErrNoSession) {
		t.Error("an old device is still logged in")
	}
	_, err = e.LogIn(ctx, "a@example.com", "long enough")
	e.want(err, ErrBadLogin)
	session, err = e.LogIn(ctx, "a@example.com", "a new password")
	e.want(err, nil)
	if e.account(session).ConfirmedAt == nil || e.queued(notify.MailPasswordChanged) != 1 {
		t.Error("the address should be confirmed, and the owner told")
	}
}

func TestChangeEmail(t *testing.T) {
	e := newMailEnv(t)
	ctx := t.Context()
	session, err := e.SignUp(ctx, "a@example.com", "long enough")
	e.want(err, nil)
	_, err = e.SignUp(ctx, "taken@example.com", "long enough")
	e.want(err, nil)
	id := e.account(session).ID
	e.want(e.ChangeEmail(ctx, id, "wrong", "b@example.com"), ErrBadLogin)
	e.want(e.ChangeEmail(ctx, id, "long enough", "junk"), ErrInvalidEmail)
	e.want(e.ChangeEmail(ctx, id, "long enough", "taken@example.com"), ErrEmailTaken)
	e.want(e.ChangeEmail(ctx, id, "long enough", "b@example.com"), nil)
	if e.account(session).Email != "a@example.com" {
		t.Error("changed before the new address was confirmed")
	}
	e.want(e.RequestReset(ctx, "a@example.com"), nil)
	reset, change := e.link(notify.MailReset), e.link(notify.MailChangeEmail)
	e.want(e.Confirm(ctx, change), nil)
	if e.account(session).Email != "b@example.com" || e.queued(notify.MailEmailChanged) != 1 {
		t.Error("not changed, or the old address wasn't told")
	}
	e.want(e.Reset(ctx, reset, "stolen password"), ErrBadLink) // sent to the old address
}

func TestDisableAccount(t *testing.T) {
	e := newMailEnv(t)
	ctx := t.Context()
	session, err := e.SignUp(ctx, "a@example.com", "long enough")
	e.want(err, nil)
	e.want(e.SetDisabled(ctx, "a@example.com", true), nil)
	if _, _, err := e.Account(ctx, session); !errors.Is(err, ErrNoSession) {
		t.Error("still logged in")
	}
	_, err = e.LogIn(ctx, "a@example.com", "long enough")
	e.want(err, ErrBadLogin)
	e.want(e.RequestReset(ctx, "a@example.com"), nil)
	if e.queued(notify.MailReset) != 0 {
		t.Error("a disabled account got a reset link")
	}
	e.want(e.SetDisabled(ctx, "a@example.com", false), nil)
	_, err = e.LogIn(ctx, "a@example.com", "long enough")
	e.want(err, nil)
}

// Someone who knew the old password must lose everything they left behind.
func TestNewPasswordStopsOldAccess(t *testing.T) {
	for _, how := range []string{"reset", "change"} {
		t.Run(how, func(t *testing.T) {
			e := newMailEnv(t)
			ctx := t.Context()
			session, err := e.SignUp(ctx, "owner@example.com", "long enough")
			e.want(err, nil)
			id := e.account(session).ID
			if _, err := e.db.Exec(ctx, `WITH p AS (INSERT INTO providers (slug, name, phone, timezone, currency) VALUES ('shop', 'Shop', '+8801711000009', 'Asia/Dhaka', 'BDT') RETURNING id)
				UPDATE accounts SET provider_id = p.id FROM p`); err != nil {
				t.Fatal(err)
			}
			if _, err := e.db.Exec(ctx, `INSERT INTO push_subscriptions (provider_id, recipient, endpoint, p256dh, auth) SELECT id, 'provider', 'https://x', 'k', 'a' FROM providers`); err != nil {
				t.Fatal(err)
			}
			e.want(e.ChangeEmail(ctx, id, "long enough", "thief@example.com"), nil)
			thief := e.link(notify.MailChangeEmail)
			if how == "reset" {
				e.want(e.RequestReset(ctx, "owner@example.com"), nil)
				e.want(e.Reset(ctx, e.link(notify.MailReset), "a new password"), nil)
			} else {
				e.want(e.ChangePassword(ctx, id, session, "long enough", "a new password"), nil)
			}
			e.want(e.Confirm(ctx, thief), ErrBadLink)
			_, err = e.LogIn(ctx, "owner@example.com", "a new password")
			e.want(err, nil)
			var n int
			if err := e.db.QueryRow(ctx, `SELECT count(*) FROM push_subscriptions`).Scan(&n); err != nil || n != 0 {
				t.Errorf("%d browsers still get the bookings (%v)", n, err)
			}
		})
	}
}
