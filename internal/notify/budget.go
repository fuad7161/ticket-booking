package notify

import (
	"context"
	"crypto/sha256"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/platform/clock"
	"bookingapp/internal/store"
)

// Priority of an email. The last 20% of the budget is kept for Critical.
type Priority int16

const (
	Critical Priority = 1 // reset: the owner is locked out without it
	// Everything else. Sign-ups are here too, because anyone can make many
	// of them: they must never use up what resets need.
	Notice Priority = 2
)

// ErrBudget: the email limit is reached, so nothing was sent.
var ErrBudget = errors.New("notify: email limit reached")

// Budget keeps email inside the free plan (PLAN.md §6 rule 17). The windows
// roll (last 24 hours, last 30 days), so the plan's own reset time doesn't
// matter.
type Budget struct {
	DB             *pgxpool.Pool
	Clock          clock.Clock
	Log            *slog.Logger
	Daily, Monthly int // 0: no limit
}

// Usage is how many emails were sent, and what the limits are.
type Usage struct{ Today, Daily, Month, Monthly, Skipped int }

func (b *Budget) Usage(ctx context.Context) (Usage, error) {
	q, now := store.New(b.DB), b.Clock.Now()
	n, err := q.CountEmails(ctx, countSince(now))
	if err != nil {
		return Usage{}, err
	}
	skipped, err := q.CountSkippedEmails(ctx, now.Add(-24*time.Hour))
	return Usage{Today: int(n.Today), Daily: b.Daily, Month: int(n.Month), Monthly: b.Monthly, Skipped: int(skipped)}, err
}

func countSince(now time.Time) store.CountEmailsParams {
	return store.CountEmailsParams{DayStart: now.Add(-24 * time.Hour), MonthStart: now.AddDate(0, 0, -30)}
}

func room(used, limit int, p Priority) bool {
	if p != Critical {
		limit = limit * 8 / 10
	}
	return used < limit
}

func (b *Budget) allows(n store.CountEmailsRow, p Priority) bool {
	return (b.Daily == 0 || room(int(n.Today), b.Daily, p)) && (b.Monthly == 0 || room(int(n.Month), b.Monthly, p))
}

// Check says up front whether an email could be sent now, to tell the user.
func (b *Budget) Check(ctx context.Context, p Priority) error {
	n, err := store.New(b.DB).CountEmails(ctx, countSince(b.Clock.Now()))
	if err != nil {
		return err
	}
	if !b.allows(n, p) {
		b.Log.Error("email limit reached, an email was refused", "today", n.Today, "last_30_days", n.Month)
		return ErrBudget
	}
	return nil
}

// reserve counts an email before it is sent, one at a time, so parallel
// sends can't go over the limit together. done records how it went.
func (b *Budget) reserve(ctx context.Context, kind string, p Priority, to string) (done func(error), err error) {
	hash := sha256.Sum256([]byte(to))
	var id int64
	allowed := false
	err = pgx.BeginFunc(ctx, b.DB, func(tx pgx.Tx) error {
		q, now := store.New(tx), b.Clock.Now()
		if err := q.LockEmailBudget(ctx); err != nil {
			return err
		}
		n, err := q.CountEmails(ctx, countSince(now))
		if err != nil {
			return err
		}
		status := "skipped_budget"
		if allowed = b.allows(n, p); allowed {
			status = "sending"
		}
		if b.Daily > 0 && allowed && int(n.Today)+1 == b.Daily*8/10 {
			b.Log.Error("80% of the daily email limit is used", "today", n.Today+1, "limit", b.Daily)
		}
		id, err = q.InsertEmailLog(ctx, store.InsertEmailLogParams{ToHash: hash[:], Kind: kind, Priority: int16(p), Status: status, CreatedAt: now})
		return err
	})
	if err != nil {
		return nil, err
	}
	if !allowed {
		b.Log.Error("email limit reached, an email was skipped", "kind", kind)
		return nil, ErrBudget
	}
	return func(sendErr error) {
		status := "sent"
		if sendErr != nil {
			status = "failed"
		}
		// Also when the job's own time is up. If this fails the email stays
		// counted, which is the safe side.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := store.New(b.DB).SetEmailStatus(ctx, store.SetEmailStatusParams{Status: status, ID: id}); err != nil {
			b.Log.Error("email log not updated", "error", err)
		}
	}, nil
}
