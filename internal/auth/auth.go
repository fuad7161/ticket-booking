package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/crypto/bcrypt"

	"bookingapp/internal/notify"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/store"
)

// SessionLength is how long a login lasts without a visit.
const SessionLength = 30 * 24 * time.Hour

const (
	minPassword = 8
	maxPassword = 72 // bytes; bcrypt can't use more
)

var (
	ErrBadLogin      = errors.New("auth: wrong email or password")
	ErrEmailTaken    = errors.New("auth: email already has an account")
	ErrInvalidEmail  = errors.New("auth: not a valid email address")
	ErrShortPassword = errors.New("auth: password is too short")
	ErrLongPassword  = errors.New("auth: password is too long")
	ErrNoSession     = errors.New("auth: not logged in")
)

// Service manages accounts and sessions.
type Service struct {
	db    *pgxpool.Pool
	clock clock.Clock
	cost  int
	dummy []byte         // compared for unknown emails, so they take as long as known ones
	mail  *notify.Outbox // nil: email is off
}

// New returns a Service. cost is the bcrypt cost; 0 means the default.
func New(db *pgxpool.Pool, clk clock.Clock, cost int) (*Service, error) {
	if cost == 0 {
		cost = bcrypt.DefaultCost // 10; more would take seconds on a small server
	}
	dummy, err := bcrypt.GenerateFromPassword([]byte("no such account"), cost)
	if err != nil {
		return nil, fmt.Errorf("auth: %w", err)
	}
	return &Service{db: db, clock: clk, cost: cost, dummy: dummy}, nil
}

// NormalizeEmail trims and lower-cases an address, or returns ErrInvalidEmail.
func NormalizeEmail(s string) (string, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	a, err := mail.ParseAddress(s)
	if err != nil || a.Address != s || len(s) > 254 {
		return "", ErrInvalidEmail
	}
	if _, domain, _ := strings.Cut(s, "@"); !strings.Contains(domain, ".") {
		return "", ErrInvalidEmail
	}
	return s, nil
}

func checkPassword(p string) error {
	switch {
	case utf8.RuneCountInString(p) < minPassword:
		return ErrShortPassword
	case len(p) > maxPassword:
		return ErrLongPassword
	}
	return nil
}

// SignUp creates an account and logs it in. The token goes in the cookie.
func (s *Service) SignUp(ctx context.Context, email, password string) (token string, err error) {
	email, err = NormalizeEmail(email)
	if err != nil {
		return "", err
	}
	if err := checkPassword(password); err != nil {
		return "", err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return "", err
	}
	err = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		q := store.New(tx)
		p := store.CreateAccountParams{Email: email, PasswordHash: string(hash)}
		if s.mail == nil { // nobody can confirm, so nobody has to
			now := s.clock.Now()
			p.ConfirmedAt = &now
		}
		a, err := q.CreateAccount(ctx, p)
		if isUnique(err) {
			return ErrEmailTaken
		}
		if err != nil {
			return err
		}
		if s.mail != nil {
			// Over the email limit the account still works; the dashboard
			// offers to send the link later.
			switch err := s.mail.Check(ctx, notify.MailVerify); {
			case errors.Is(err, ErrMailBudget):
			case err != nil:
				return err
			default:
				if err := s.sendLink(ctx, tx, a.ID, notify.MailVerify, a.Email, verifyLife); err != nil {
					return err
				}
			}
		}
		token, err = s.startSession(ctx, q, a.ID)
		return err
	})
	return token, err
}

// LogIn checks the password and starts a session. Any mistake is
// ErrBadLogin, so nobody learns which emails have an account.
func (s *Service) LogIn(ctx context.Context, email, password string) (token string, err error) {
	q := store.New(s.db)
	hash, id := s.dummy, int64(0)
	if email, err = NormalizeEmail(email); err == nil {
		a, err := q.GetAccountByEmail(ctx, email)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
		if err == nil {
			hash, id = []byte(a.PasswordHash), a.ID
			if a.DisabledAt != nil {
				id = 0
			}
		}
	}
	if err := bcrypt.CompareHashAndPassword(hash, []byte(password)); err != nil || id == 0 {
		return "", ErrBadLogin
	}
	if err := q.DeleteExpiredSessions(ctx, s.clock.Now()); err != nil {
		return "", err
	}
	return s.startSession(ctx, q, id)
}

// Account returns who a session belongs to, or ErrNoSession. Its ProviderID
// is the business open in this browser. A session in
// use is extended (at most once a day). renewed tells the caller to send the
// cookie again with a new lifetime.
func (s *Service) Account(ctx context.Context, token string) (a store.Account, renewed bool, err error) {
	hash, ok := hashToken(token)
	if !ok {
		return a, false, ErrNoSession
	}
	q, now := store.New(s.db), s.clock.Now()
	row, err := q.GetSessionAccount(ctx, store.GetSessionAccountParams{TokenHash: hash, Now: now})
	if errors.Is(err, pgx.ErrNoRows) {
		return a, false, ErrNoSession
	}
	if err != nil {
		return a, false, err
	}
	if row.Account.DisabledAt != nil {
		return a, false, ErrNoSession
	}
	if row.ExpiresAt.Sub(now) < SessionLength-24*time.Hour {
		if err := q.ExtendSession(ctx, store.ExtendSessionParams{TokenHash: hash, ExpiresAt: now.Add(SessionLength)}); err != nil {
			return a, false, err
		}
		renewed = true
	}
	if row.OpenProviderID != nil {
		row.Account.ProviderID = row.OpenProviderID
	}
	return row.Account, renewed, nil
}

// OpenBusiness shows another of the owner's businesses in this browser only.
// It reports false for one that isn't theirs.
func (s *Service) OpenBusiness(ctx context.Context, token string, providerID int64) (bool, error) {
	hash, ok := hashToken(token)
	if !ok {
		return false, ErrNoSession
	}
	n, err := store.New(s.db).SetSessionProvider(ctx, store.SetSessionProviderParams{ProviderID: providerID, TokenHash: hash})
	return n == 1, err
}

// LogOut ends one session. An unknown token is fine.
func (s *Service) LogOut(ctx context.Context, token string) error {
	hash, ok := hashToken(token)
	if !ok {
		return nil
	}
	return store.New(s.db).DeleteSession(ctx, hash)
}

// ChangePassword needs the current password, and logs out every device
// except the one with this token.
func (s *Service) ChangePassword(ctx context.Context, accountID int64, token, current, next string) error {
	keep, ok := hashToken(token)
	if !ok {
		return ErrNoSession
	}
	a, err := store.New(s.db).GetAccount(ctx, accountID)
	if err != nil {
		return err
	}
	if bcrypt.CompareHashAndPassword([]byte(a.PasswordHash), []byte(current)) != nil {
		return ErrBadLogin
	}
	return s.setPassword(ctx, accountID, keep, next)
}

// ResetPassword gives an account a new random password and logs out every
// device. For the operator's command line only.
func (s *Service) ResetPassword(ctx context.Context, email string) (password string, err error) {
	a, err := s.find(ctx, email)
	if err != nil {
		return "", err
	}
	password = rand.Text()[:16]
	return password, s.setPassword(ctx, a.ID, []byte{}, password)
}

func (s *Service) setPassword(ctx context.Context, accountID int64, keep []byte, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), s.cost)
	if err != nil {
		return err
	}
	return s.withAccount(ctx, accountID, func(tx pgx.Tx, a store.Account) error {
		return s.storePassword(ctx, tx, a, hash, keep)
	})
}

// storePassword also logs out the other devices, stops everything a person
// with the old password may have left behind, and tells the owner.
func (s *Service) storePassword(ctx context.Context, tx pgx.Tx, a store.Account, hash, keep []byte) error {
	q := store.New(tx)
	if err := q.SetAccountPassword(ctx, store.SetAccountPasswordParams{ID: a.ID, PasswordHash: string(hash)}); err != nil {
		return err
	}
	if err := q.DeleteOtherSessions(ctx, store.DeleteOtherSessionsParams{AccountID: a.ID, KeepHash: keep}); err != nil {
		return err
	}
	for _, kind := range []string{notify.MailChangeEmail, notify.MailReset} {
		if err := q.UseAccountTokens(ctx, store.UseAccountTokensParams{Now: s.clock.Now(), AccountID: a.ID, Kind: kind}); err != nil {
			return err
		}
	}
	all, err := q.ListAccountProviders(ctx, a.ID)
	if err != nil {
		return err
	}
	for _, p := range all { // the owner's own browser signs up again by itself
		if err := q.DeleteProviderPush(ctx, p.ID); err != nil {
			return err
		}
	}
	if s.mail != nil {
		if _, err := s.mail.Add(ctx, tx, notify.MailPasswordChanged, a.Email); err != nil {
			return err
		}
	}
	return s.audit(ctx, q, a, "account.password")
}

// SetProfile saves the owner's own name and phone number. Both may be empty.
func (s *Service) SetProfile(ctx context.Context, accountID int64, name, phone string) error {
	return s.withAccount(ctx, accountID, func(tx pgx.Tx, a store.Account) error {
		q := store.New(tx)
		if err := q.SetAccountProfile(ctx, store.SetAccountProfileParams{ID: a.ID, Name: name, Phone: phone}); err != nil {
			return err
		}
		return s.audit(ctx, q, a, "account.profile")
	})
}

// Devices is how many browsers are logged in.
func (s *Service) Devices(ctx context.Context, accountID int64) (int, error) {
	n, err := store.New(s.db).CountSessions(ctx, store.CountSessionsParams{AccountID: accountID, Now: s.clock.Now()})
	return int(n), err
}

// LogOutOthers logs out every device except the one with this token.
func (s *Service) LogOutOthers(ctx context.Context, accountID int64, token string) error {
	keep, ok := hashToken(token)
	if !ok {
		return ErrNoSession
	}
	return s.withAccount(ctx, accountID, func(tx pgx.Tx, a store.Account) error {
		q := store.New(tx)
		if err := q.DeleteOtherSessions(ctx, store.DeleteOtherSessionsParams{AccountID: a.ID, KeepHash: keep}); err != nil {
			return err
		}
		all, err := q.ListAccountProviders(ctx, a.ID)
		if err != nil {
			return err
		}
		for _, p := range all { // no more notifications there; this browser signs up again by itself
			if err := q.DeleteProviderPush(ctx, p.ID); err != nil {
				return err
			}
		}
		return s.audit(ctx, q, a, "account.logout_others")
	})
}

func (s *Service) find(ctx context.Context, email string) (store.Account, error) {
	email, err := NormalizeEmail(email)
	if err != nil {
		return store.Account{}, err
	}
	a, err := store.New(s.db).GetAccountByEmail(ctx, email)
	if errors.Is(err, pgx.ErrNoRows) {
		return a, fmt.Errorf("no account with the email %s", email)
	}
	return a, err
}

func (s *Service) startSession(ctx context.Context, q *store.Queries, accountID int64) (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	hash := sha256.Sum256(b)
	err := q.CreateSession(ctx, store.CreateSessionParams{
		TokenHash: hash[:], AccountID: accountID, ExpiresAt: s.clock.Now().Add(SessionLength),
	})
	return base64.RawURLEncoding.EncodeToString(b), err
}

func hashToken(token string) ([]byte, bool) {
	b, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(b) != 32 {
		return nil, false
	}
	hash := sha256.Sum256(b)
	return hash[:], true
}

func isUnique(err error) bool {
	var pg *pgconn.PgError
	return errors.As(err, &pg) && pg.Code == "23505"
}
