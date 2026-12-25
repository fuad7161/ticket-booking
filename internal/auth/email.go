package auth

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"golang.org/x/crypto/bcrypt"

	"bookingapp/internal/booking"
	"bookingapp/internal/notify"
	"bookingapp/internal/store"
)

// Email flows. Without an Outbox (email is off) accounts count as confirmed
// at sign-up and only the operator can reset a password.

const (
	verifyLife = 48 * time.Hour
	resetLife  = time.Hour
	// One account's emails: 1 per 10 minutes, 5 per day of each kind.
	mailEvery  = 10 * time.Minute
	mailPerDay = 5
)

var (
	ErrMailOff    = errors.New("auth: email is off")
	ErrMailSoon   = errors.New("auth: an email was just sent")
	ErrBadLink    = errors.New("auth: link is wrong, used or too old")
	ErrMailBudget = notify.ErrBudget
)

// UseMail turns on the email flows.
func (s *Service) UseMail(o *notify.Outbox) { s.mail = o }

// MailOn reports whether owners get emails (and must confirm theirs).
func (s *Service) MailOn() bool { return s.mail != nil }

// sendLink queues an email with a one-time link, within the account's
// limits. The account must be locked by tx.
func (s *Service) sendLink(ctx context.Context, tx pgx.Tx, accountID int64, kind, to string, life time.Duration) error {
	q, now := store.New(tx), s.clock.Now()
	sent, err := q.ListAccountTokenTimes(ctx, store.ListAccountTokenTimesParams{AccountID: accountID, Kind: kind, Since: now.Add(-24 * time.Hour)})
	if err != nil {
		return err
	}
	if len(sent) >= mailPerDay || (len(sent) > 0 && now.Sub(sent[0]) < mailEvery) {
		return ErrMailSoon
	}
	secret, err := s.mail.Add(ctx, tx, kind, to)
	if err != nil {
		return err
	}
	hash, _ := hashToken(secret)
	return q.CreateAccountToken(ctx, store.CreateAccountTokenParams{
		TokenHash: hash, AccountID: accountID, Kind: kind, Email: to, ExpiresAt: now.Add(life), CreatedAt: now,
	})
}

// SendConfirmation emails the confirmation link again.
func (s *Service) SendConfirmation(ctx context.Context, accountID int64) error {
	if s.mail == nil {
		return ErrMailOff
	}
	if err := s.mail.Check(ctx, notify.MailVerify); err != nil {
		return err
	}
	return s.withAccount(ctx, accountID, func(tx pgx.Tx, a store.Account) error {
		if a.ConfirmedAt != nil {
			return nil
		}
		return s.sendLink(ctx, tx, a.ID, notify.MailVerify, a.Email, verifyLife)
	})
}

// Confirm uses a link that confirms an email address: the first one, or a
// new one, which then becomes the login.
func (s *Service) Confirm(ctx context.Context, token string) error {
	return s.useLink(ctx, token, []string{notify.MailVerify, notify.MailChangeEmail}, func(tx pgx.Tx, a store.Account, link store.AccountToken) error {
		q := store.New(tx)
		if link.Kind == notify.MailVerify {
			if link.Email != a.Email { // the email changed since
				return ErrBadLink
			}
			if err := q.ConfirmAccount(ctx, store.ConfirmAccountParams{ID: a.ID, At: s.clock.Now()}); err != nil {
				return err
			}
			return s.audit(ctx, q, a, "account.confirm")
		}
		if err := q.SetAccountEmail(ctx, store.SetAccountEmailParams{ID: a.ID, Email: link.Email}); err != nil {
			if isUnique(err) {
				return ErrEmailTaken
			}
			return err
		}
		if err := q.ConfirmAccount(ctx, store.ConfirmAccountParams{ID: a.ID, At: s.clock.Now()}); err != nil {
			return err
		}
		// A reset link sent to the old address must stop working.
		if err := q.UseAccountTokens(ctx, store.UseAccountTokensParams{Now: s.clock.Now(), AccountID: a.ID, Kind: notify.MailReset}); err != nil {
			return err
		}
		if _, err := s.mail.Add(ctx, tx, notify.MailEmailChanged, a.Email); err != nil {
			return err
		}
		return s.audit(ctx, q, a, "account.email")
	})
}

// RequestReset emails a link to choose a new password. It returns nil for an
// unknown email or one that just got a link too, so nobody learns who has an
// account.
func (s *Service) RequestReset(ctx context.Context, email string) error {
	if s.mail == nil {
		return ErrMailOff
	}
	email, err := NormalizeEmail(email)
	if err != nil {
		return err
	}
	if err := s.mail.Check(ctx, notify.MailReset); err != nil { // before the lookup: the same answer for everyone
		return err
	}
	a, err := store.New(s.db).GetAccountByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && a.DisabledAt != nil) {
		return nil
	}
	if err != nil {
		return err
	}
	err = s.withAccount(ctx, a.ID, func(tx pgx.Tx, a store.Account) error {
		return s.sendLink(ctx, tx, a.ID, notify.MailReset, a.Email, resetLife)
	})
	if errors.Is(err, ErrMailSoon) {
		return nil
	}
	return err
}

// CheckReset says whether a reset link still works, before showing the form.
func (s *Service) CheckReset(ctx context.Context, token string) error {
	hash, ok := hashToken(token)
	if !ok {
		return ErrBadLink
	}
	_, err := store.New(s.db).GetAccountToken(ctx, store.GetAccountTokenParams{TokenHash: hash, Kind: notify.MailReset, Now: s.clock.Now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrBadLink
	}
	return err
}

// Reset sets a new password with a reset link and logs out every device.
func (s *Service) Reset(ctx context.Context, token, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	if err := s.CheckReset(ctx, token); err != nil { // before the slow hash
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return err
	}
	return s.useLink(ctx, token, []string{notify.MailReset}, func(tx pgx.Tx, a store.Account, link store.AccountToken) error {
		if link.Email != a.Email {
			return ErrBadLink
		}
		// The link proves the address works, so it is confirmed as well.
		if err := store.New(tx).ConfirmAccount(ctx, store.ConfirmAccountParams{ID: a.ID, At: s.clock.Now()}); err != nil {
			return err
		}
		return s.storePassword(ctx, tx, a, hash, []byte{})
	})
}

// ChangeEmail sends a link to the new address. The login changes only once
// that link is used.
func (s *Service) ChangeEmail(ctx context.Context, accountID int64, password, email string) error {
	if s.mail == nil {
		return ErrMailOff
	}
	a, err := store.New(s.db).GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(password)) != nil {
		return ErrBadLogin
	}
	if email, err = NormalizeEmail(email); err != nil {
		return err
	}
	if _, err := store.New(s.db).GetAccountByEmail(ctx, email); err == nil {
		return ErrEmailTaken
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if err := s.mail.Check(ctx, notify.MailChangeEmail); err != nil {
		return err
	}
	return s.withAccount(ctx, accountID, func(tx pgx.Tx, a store.Account) error {
		return s.sendLink(ctx, tx, a.ID, notify.MailChangeEmail, email, verifyLife)
	})
}

// useLink runs fn once for a valid link, with the account locked, and then
// makes that link and older ones of its kind useless.
func (s *Service) useLink(ctx context.Context, token string, kinds []string, fn func(pgx.Tx, store.Account, store.AccountToken) error) error {
	hash, ok := hashToken(token)
	if !ok || s.mail == nil {
		return ErrBadLink
	}
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q, now := store.New(tx), s.clock.Now()
		find := func(kind string) (store.AccountToken, error) {
			return q.GetAccountToken(ctx, store.GetAccountTokenParams{TokenHash: hash, Kind: kind, Now: now})
		}
		var link store.AccountToken
		err := pgx.ErrNoRows
		for kind := range slices.Values(kinds) {
			if link, err = find(kind); !errors.Is(err, pgx.ErrNoRows) {
				break
			}
		}
		if err == nil {
			var a store.Account
			if a, err = q.LockAccount(ctx, link.AccountID); err != nil {
				return err
			}
			if a.DisabledAt != nil {
				return ErrBadLink
			}
			// Again under the lock: a double tap may have used it.
			if link, err = find(link.Kind); err == nil {
				if err := fn(tx, a, link); err != nil {
					return err
				}
				return q.UseAccountTokens(ctx, store.UseAccountTokensParams{Now: now, AccountID: a.ID, Kind: link.Kind})
			}
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrBadLink
		}
		return err
	})
}

func (s *Service) withAccount(ctx context.Context, id int64, fn func(pgx.Tx, store.Account) error) error {
	return pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		a, err := store.New(tx).LockAccount(ctx, id)
		if err != nil {
			return err
		}
		return fn(tx, a)
	})
}

// audit records account changes once there is a business to file them under.
func (s *Service) audit(ctx context.Context, q *store.Queries, a store.Account, action string) error {
	if a.ProviderID == nil {
		return nil
	}
	return booking.AuditTx(ctx, q, *a.ProviderID, booking.Provider, action, "account", a.ID, nil, nil)
}

// SetDisabled turns an account off (abuse) or on again: no login, and its
// public pages are gone. Bookings stay. For the operator's command line only.
func (s *Service) SetDisabled(ctx context.Context, email string, off bool) error {
	a, err := s.find(ctx, email)
	if err != nil {
		return err
	}
	return s.withAccount(ctx, a.ID, func(tx pgx.Tx, a store.Account) error {
		q := store.New(tx)
		var at *time.Time
		action := "account.enable"
		if off {
			now := s.clock.Now()
			at, action = &now, "account.disable"
			if err := q.DeleteOtherSessions(ctx, store.DeleteOtherSessionsParams{AccountID: a.ID, KeepHash: []byte{}}); err != nil {
				return err
			}
		}
		if err := q.SetAccountDisabled(ctx, store.SetAccountDisabledParams{ID: a.ID, DisabledAt: at}); err != nil {
			return err
		}
		all, err := q.ListAccountProviders(ctx, a.ID)
		if err != nil {
			return err
		}
		for _, p := range all {
			if err := q.SetProviderArchived(ctx, store.SetProviderArchivedParams{ID: p.ID, ArchivedAt: at}); err != nil {
				return err
			}
			if err := booking.AuditTx(ctx, q, p.ID, booking.System, action, "account", a.ID, nil, nil); err != nil {
				return err
			}
		}
		return nil
	})
}
