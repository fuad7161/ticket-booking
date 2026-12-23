// Command app runs the booking app.
//
//	app            start the web server (same as "app serve")
//	app serve      start the web server
//	app migrate    run database migrations: up (default), down, status, version
//	app reset-password EMAIL  give an owner a new random password
//	app seed       add demo providers (a barber and a yoga studio); dev only
package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/riverqueue/river"
	"github.com/riverqueue/river/riverdriver/riverpgxv5"

	"bookingapp/internal/auth"
	"bookingapp/internal/booking"
	"bookingapp/internal/business"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/config"
	"bookingapp/internal/platform/db"
	"bookingapp/internal/schedule"
	"bookingapp/internal/server"
	"bookingapp/internal/store"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger := newLogger(cfg)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cmd := "serve"
	if len(args) > 0 {
		cmd, args = args[0], args[1:]
	}

	switch cmd {
	case "serve":
		return serve(ctx, cfg, logger)
	case "migrate":
		return migrate(ctx, cfg, args)
	case "reset-password":
		return resetPassword(ctx, cfg, args)
	case "seed":
		return seed(ctx, cfg, logger)
	default:
		return fmt.Errorf("unknown command %q (use serve, migrate, reset-password or seed)", cmd)
	}
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.IsProd() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func migrate(ctx context.Context, cfg config.Config, args []string) error {
	command := "up"
	if len(args) > 0 {
		command, args = args[0], args[1:]
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	return db.Migrate(ctx, pool, command, args...)
}

// resetPassword is for an owner who can't log in, after checking by phone
// that it is really them. It prints the new password once.
func resetPassword(ctx context.Context, cfg config.Config, args []string) error {
	if len(args) != 1 {
		return errors.New("use: app reset-password owner@example.com")
	}
	pool, err := db.Open(ctx, cfg.DatabaseURL, 2)
	if err != nil {
		return err
	}
	defer pool.Close()
	accounts, err := auth.New(pool, clock.Real{}, 0)
	if err != nil {
		return err
	}
	password, err := accounts.ResetPassword(ctx, args[0])
	if err != nil {
		return err
	}
	fmt.Printf("New password: %s\nEvery device was logged out. Ask the owner to change it under Account.\n", password)
	return nil
}

func serve(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	pool, err := db.Open(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return err
	}
	defer pool.Close()

	if cfg.MigrateOnStart {
		if err := db.Migrate(ctx, pool, "up"); err != nil {
			return fmt.Errorf("migrate on start: %w", err)
		}
	}

	// Hashed so the key has a fixed length and differs from other uses of
	// the secret.
	tokenKey := sha256.Sum256([]byte("booking-manage-links\x00" + cfg.SessionSecret))
	engine, err := booking.New(booking.Config{DB: pool, Clock: clock.Real{}, TokenKey: tokenKey[:]})
	if err != nil {
		return err
	}

	jobs, err := startJobs(ctx, pool, logger)
	if err != nil {
		return err
	}

	accounts, err := auth.New(pool, clock.Real{}, 0)
	if err != nil {
		return err
	}

	handler := server.New(server.Deps{
		Config:   cfg,
		Logger:   logger,
		Clock:    clock.Real{},
		DB:       pool,
		Queries:  store.New(pool),
		Bookings: engine,
		Auth:     accounts,
		Business: business.New(pool, clock.Real{}, schedule.NewGenerator(pool, clock.Real{})),
	})
	srv := server.NewHTTPServer(cfg.Addr, handler)

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server started", "addr", cfg.Addr, "env", cfg.Env, "base_url", cfg.BaseURL.String())
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
		close(errCh)
	}()

	select {
	case err := <-errCh:
		// The server failed (for example the port is taken): stop the jobs too.
		stopCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
		defer cancel()
		_ = jobs.Stop(stopCtx)
		return err
	case <-ctx.Done():
	}

	// Graceful shutdown: stop accepting new requests and let running ones
	// (for example a booking transaction) finish.
	logger.Info("shutting down", "timeout", cfg.ShutdownTimeout)
	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownTimeout)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("shutdown: %w", err)
	}
	// Then let running jobs finish (they stop taking new ones first).
	if err := jobs.Stop(shutdownCtx); err != nil {
		logger.Warn("background jobs did not stop cleanly", "err", err)
	}
	logger.Info("stopped")
	return nil
}

// startJobs starts the river job queue: the daily slot roll-forward now,
// notification jobs in M5.
func startJobs(ctx context.Context, pool *pgxpool.Pool, logger *slog.Logger) (*river.Client[pgx.Tx], error) {
	gen := schedule.NewGenerator(pool, clock.Real{})
	workers := river.NewWorkers()
	river.AddWorker(workers, schedule.NewRollForwardWorker(gen, logger))
	client, err := river.NewClient(riverpgxv5.New(pool), &river.Config{
		Logger:       logger,
		Queues:       map[string]river.QueueConfig{river.QueueDefault: {MaxWorkers: 4}},
		Workers:      workers,
		PeriodicJobs: schedule.PeriodicJobs(),
		JobTimeout:   time.Minute,
	})
	if err != nil {
		return nil, fmt.Errorf("job queue: %w", err)
	}
	// Not ctx: a cancelled start context makes river stop abruptly. Shutdown
	// stops it gracefully with Stop instead.
	if err := client.Start(context.WithoutCancel(ctx)); err != nil {
		return nil, fmt.Errorf("start job queue: %w", err)
	}
	return client, nil
}
