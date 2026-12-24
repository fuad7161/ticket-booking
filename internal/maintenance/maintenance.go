// Package maintenance is the nightly job: it checks that bookings are
// consistent and clears out data that is no longer needed.
package maintenance

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"

	"bookingapp/internal/booking"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/schedule"
	"bookingapp/internal/store"
)

// Args is the nightly run.
type Args struct{}

func (Args) Kind() string { return "maintenance.nightly" }

func (Args) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByPeriod: 24 * time.Hour}}
}

type Worker struct {
	river.WorkerDefaults[Args]
	DB              *pgxpool.Pool
	Clock           clock.Clock
	Log             *slog.Logger
	Engine          *booking.Engine
	RetentionMonths int // 0: keep customers' data
}

func (w *Worker) Timeout(*river.Job[Args]) time.Duration { return 10 * time.Minute }

func (w *Worker) Work(ctx context.Context, _ *river.Job[Args]) error { return w.Run(ctx) }

// Run does every task, also when an earlier one failed.
func (w *Worker) Run(ctx context.Context) error {
	q, now := store.New(w.DB), w.Clock.Now()
	var errs []error

	problems, err := booking.CheckInvariants(ctx, w.DB)
	errs = append(errs, err)
	for _, p := range problems { // an error, so it raises an alert
		w.Log.Error("bookings are inconsistent", "problem", p, "count", len(problems))
	}

	errs = append(errs,
		q.DeleteExpiredSessions(ctx, now),
		q.DeleteOldAccountTokens(ctx, now.AddDate(0, 0, -7)),
		q.DeleteOldBookingPush(ctx, now.AddDate(0, 0, -7)),
		q.DeleteOldEmailLog(ctx, now.AddDate(0, 0, -90)),
	)
	removed := 0
	if w.RetentionMonths > 0 {
		removed, err = w.Engine.AnonymizeInactive(ctx, now.AddDate(0, -w.RetentionMonths, 0))
		errs = append(errs, err)
	}
	w.Log.Info("nightly check done", "problems", len(problems), "customers_anonymized", removed)
	return errors.Join(errs...)
}

// PeriodicJobs runs it at 20:30 UTC, the middle of the night in Dhaka, and
// when the app starts: a free server may be asleep at night. At most once a day.
func PeriodicJobs() []*river.PeriodicJob {
	return []*river.PeriodicJob{river.NewPeriodicJob(
		schedule.DailyAt(20, 30),
		func() (river.JobArgs, *river.InsertOpts) { return Args{}, nil },
		&river.PeriodicJobOpts{ID: "maintenance.nightly", RunOnStart: true},
	)}
}
