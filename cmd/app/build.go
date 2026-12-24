package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"text/tabwriter"
	"time"

	webpush "github.com/SherClockHolmes/webpush-go"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"bookingapp/internal/auth"
	"bookingapp/internal/booking"
	"bookingapp/internal/business"
	"bookingapp/internal/maintenance"
	"bookingapp/internal/notify"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/config"
	"bookingapp/internal/platform/db"
	"bookingapp/internal/schedule"
	"bookingapp/internal/server"
	"bookingapp/internal/store"
	"bookingapp/web/components/landing"
)

// built is the app, ready to start.
type built struct {
	deps server.Deps
	jobs *river.Client[pgx.Tx]
}

// secretKey derives a key for one use, so no two uses share one.
func secretKey(cfg config.Config, use string) []byte {
	k := sha256.Sum256([]byte(use + "\x00" + cfg.SessionSecret))
	return k[:]
}

// build wires every part together.
func build(cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool, clk clock.Clock) (built, error) {
	// Handlers and the engine only insert jobs; the client further down works them.
	insert, err := river.NewClient(riverpgxv5.New(pool), &river.Config{Logger: logger})
	if err != nil {
		return built{}, fmt.Errorf("job queue: %w", err)
	}
	gen := schedule.NewGenerator(pool, clk)
	workers := river.NewWorkers()
	river.AddWorker(workers, schedule.NewRollForwardWorker(gen, logger))

	queue := notify.QueueName(string(cfg.Env))
	pushOn := cfg.VAPIDPublicKey != ""
	engineConfig := booking.Config{DB: pool, Clock: clk, TokenKey: secretKey(cfg, "booking-manage-links")}
	hooks := &notify.Hooks{Jobs: insert, Clock: clk, Queue: queue}
	if pushOn {
		engineConfig.Hooks = hooks
	}
	engine, err := booking.New(engineConfig)
	if err != nil {
		return built{}, err
	}
	deps := server.Deps{
		Config: cfg, Logger: logger, Clock: clk, DB: pool, Queries: store.New(pool), Bookings: engine,
		Business: business.New(pool, clk, gen),
	}
	// These jobs stay registered with push off: some may still be waiting.
	sender := &notify.Sender{DB: pool, Clock: clk, Engine: engine, Pusher: noPush{}}
	if pushOn {
		subject := cfg.ContactEmail
		if subject == "" {
			subject = cfg.BaseURL.String()
		}
		sender.Pusher = notify.NewWebPush(cfg.VAPIDPublicKey, cfg.VAPIDPrivateKey, subject)
		deps.Push = &notify.Subscriptions{DB: pool, Hooks: hooks}
	}
	river.AddWorker(workers, &notify.PushWorker{Sender: sender})
	river.AddWorker(workers, &notify.ReminderWorker{Sender: sender})
	river.AddWorker(workers, &maintenance.Worker{DB: pool, Clock: clk, Log: logger, Engine: engine, RetentionMonths: cfg.RetentionMonths})

	if deps.Auth, err = auth.New(pool, clk, 0); err != nil {
		return built{}, err
	}
	if mailer := notify.NewMailer(cfg.Mail, os.Stdout); mailer != nil {
		key := secretKey(cfg, "account-links")
		var budget *notify.Budget
		if cfg.Mail.Driver == config.MailBrevo {
			budget = emailBudget(cfg, logger, pool, clk)
		}
		deps.Auth.UseMail(&notify.Outbox{Jobs: insert, Key: key, Budget: budget, Queue: queue})
		river.AddWorker(workers, &notify.EmailWorker{Mailer: mailer, Budget: budget, Key: key, BaseURL: cfg.BaseURL, Site: landing.Brand, Contact: cfg.ContactEmail})
	} else {
		river.AddWorker(workers, river.WorkFunc(func(context.Context, *river.Job[notify.EmailArgs]) error {
			return river.JobCancel(errors.New("email is off"))
		}))
	}

	jobs, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger:       logger,
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 2}, queue: {MaxWorkers: 3}},
		Workers:      workers,
		PeriodicJobs: append(schedule.PeriodicJobs(), maintenance.PeriodicJobs()...),
		JobTimeout:   time.Minute,
	})
	if err != nil {
		return built{}, fmt.Errorf("job queue: %w", err)
	}
	return built{deps: deps, jobs: jobs}, nil
}

type noPush struct{}

func (noPush) Push(context.Context, store.PushSubscription, []byte) error { return nil }

func emailBudget(cfg config.Config, logger *slog.Logger, pool *pgxpool.Pool, clk clock.Clock) *notify.Budget {
	return &notify.Budget{DB: pool, Clock: clk, Log: logger, Daily: cfg.Mail.DailyLimit, Monthly: cfg.Mail.MonthlyLimit}
}

// vapidKeys prints a new key pair for web push. It needs no settings.
func vapidKeys() error {
	private, public, err := webpush.GenerateVAPIDKeys()
	if err != nil {
		return err
	}
	fmt.Printf("VAPID_PUBLIC_KEY=%s\nVAPID_PRIVATE_KEY=%s\n", public, private)
	return nil
}

// admin has the operator's small tools.
func admin(ctx context.Context, cfg config.Config, logger *slog.Logger, cmd string, args []string) error {
	pool, err := db.Open(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer pool.Close()

	switch cmd {
	case "accounts":
		rows, err := store.New(pool).ListAccountsForAdmin(ctx)
		if err != nil {
			return err
		}
		w := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintln(w, "EMAIL\tBUSINESS\tLINK\tBOOKINGS\tJOINED\tSTATE")
		for _, r := range rows {
			state := "ok"
			switch {
			case r.DisabledAt != nil:
				state = "disabled"
			case r.ConfirmedAt == nil:
				state = "email not confirmed"
			}
			fmt.Fprintf(w, "%s\t%s\t/%s\t%d\t%s\t%s\n", r.Email, r.Business, r.Slug, r.Bookings, r.CreatedAt.Format("2006-01-02"), state)
		}
		return w.Flush()
	case "disable", "enable":
		if len(args) != 1 {
			return fmt.Errorf("use: app %s owner@example.com", cmd)
		}
		accounts, err := auth.New(pool, clock.Real{}, 0)
		if err != nil {
			return err
		}
		if err := accounts.SetDisabled(ctx, args[0], cmd == "disable"); err != nil {
			return err
		}
		fmt.Printf("%s: %sd\n", args[0], cmd)
	case "email-usage":
		u, err := emailBudget(cfg, logger, pool, clock.Real{}).Usage(ctx)
		if err != nil {
			return err
		}
		limit := func(n int) string {
			if n == 0 {
				return "no limit"
			}
			return fmt.Sprint("limit ", n)
		}
		fmt.Printf("Last 24 hours: %d sent (%s), %d skipped\nLast 30 days: %d sent (%s)\n", u.Today, limit(u.Daily), u.Skipped, u.Month, limit(u.Monthly))
	case "check":
		problems, err := booking.CheckInvariants(ctx, pool)
		if err != nil {
			return err
		}
		for _, p := range problems {
			fmt.Println(p)
		}
		if len(problems) > 0 {
			return fmt.Errorf("%d problems found", len(problems))
		}
		fmt.Println("All bookings are consistent.")
	}
	return nil
}
