package schedule

import (
	"context"
	"log/slog"
	"time"

	"github.com/riverqueue/river"
)

// RollForwardArgs is the daily job that keeps every service's slots
// generated max_advance_days ahead (PLAN.md §6 rule 8).
type RollForwardArgs struct{}

func (RollForwardArgs) Kind() string { return "schedule.roll_forward" }

// InsertOpts: one attempt per day is plenty, and a stuck run must not pile up.
func (RollForwardArgs) InsertOpts() river.InsertOpts {
	return river.InsertOpts{MaxAttempts: 3, UniqueOpts: river.UniqueOpts{ByPeriod: time.Hour}}
}

// RollForwardWorker runs Generator.SyncAll.
type RollForwardWorker struct {
	river.WorkerDefaults[RollForwardArgs]
	gen *Generator
	log *slog.Logger
}

// NewRollForwardWorker returns the worker to register with river.AddWorker.
func NewRollForwardWorker(gen *Generator, log *slog.Logger) *RollForwardWorker {
	return &RollForwardWorker{gen: gen, log: log}
}

func (w *RollForwardWorker) Work(ctx context.Context, _ *river.Job[RollForwardArgs]) error {
	return w.gen.SyncAll(ctx, w.log)
}

// Timeout: a full roll-forward is a few thousand inserts at most.
func (w *RollForwardWorker) Timeout(*river.Job[RollForwardArgs]) time.Duration {
	return 10 * time.Minute
}

// PeriodicJobs returns the schedule's periodic jobs: the roll-forward, daily
// at 00:15 UTC and once whenever the app starts (so a deploy or outage never
// leaves the horizon short).
func PeriodicJobs() []*river.PeriodicJob {
	return []*river.PeriodicJob{
		river.NewPeriodicJob(
			DailyAt(0, 15),
			func() (river.JobArgs, *river.InsertOpts) { return RollForwardArgs{}, nil },
			&river.PeriodicJobOpts{ID: "schedule.roll_forward", RunOnStart: true},
		),
	}
}

// daily is a river.PeriodicSchedule that fires once a day at hh:mm UTC.
type daily struct{ hour, minute int }

// DailyAt returns a schedule that fires every day at hh:mm UTC.
func DailyAt(hour, minute int) river.PeriodicSchedule { return daily{hour, minute} }

func (d daily) Next(now time.Time) time.Time {
	now = now.UTC()
	next := time.Date(now.Year(), now.Month(), now.Day(), d.hour, d.minute, 0, 0, time.UTC)
	if !next.After(now) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}
