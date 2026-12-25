// Command app runs the booking app.
//
//	app            start the web server (same as "app serve")
//	app serve      start the web server
//	app migrate    run database migrations: up (default), down, status, version
//	app reset-password EMAIL  give an owner a new random password
//	app accounts   list owners and their businesses
//	app disable EMAIL | enable EMAIL  turn an owner's account and page off or on
//	app payments   subscription payments waiting to be checked
//	app confirm-payment N | reject-payment N  the money arrived, or it didn't
//	app email-usage  emails sent, compared to the limits
//	app check      check that all bookings are consistent (also after a restore)
//	app vapid-keys  make a key pair for web push
//	app seed       add demo providers (a barber and a yoga studio); dev only
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"

	"bookingapp/internal/auth"
	"bookingapp/internal/platform/alert"
	"bookingapp/internal/platform/clock"
	"bookingapp/internal/platform/config"
	"bookingapp/internal/platform/db"
	"bookingapp/internal/server"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) > 0 && args[0] == "vapid-keys" {
		return vapidKeys()
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	logger, flush := newLogger(cfg)
	defer flush()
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
	case "accounts", "disable", "enable", "email-usage", "check", "payments", "confirm-payment", "reject-payment":
		return admin(ctx, cfg, logger, cmd, args)
	default:
		return fmt.Errorf("unknown command %q (use serve, migrate, seed, reset-password, accounts, disable, enable, payments, confirm-payment, reject-payment, email-usage, check or vapid-keys)", cmd)
	}
}

// newLogger returns the logger and what to call before exiting.
func newLogger(cfg config.Config) (*slog.Logger, func()) {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	var h slog.Handler = slog.NewTextHandler(os.Stdout, opts)
	if cfg.IsProd() {
		h = slog.NewJSONHandler(os.Stdout, opts)
	}
	if cfg.AlertWebhookURL == "" {
		return slog.New(h), func() {}
	}
	withAlerts, flush := alert.New(h, cfg.AlertWebhookURL, cfg.BaseURL.Host)
	return slog.New(withAlerts), flush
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
	if cfg.MigrateOnStart {
		if err := migrate(ctx, cfg, nil); err != nil {
			return fmt.Errorf("migrate on start: %w", err)
		}
	}
	pool, err := db.OpenServing(ctx, cfg.DatabaseURL, cfg.DBMaxConns)
	if err != nil {
		return err
	}
	defer pool.Close()

	a, err := build(cfg, logger, pool, clock.Real{})
	if err != nil {
		return err
	}
	jobs := a.jobs
	// Not ctx: a cancelled start context makes river stop abruptly. Shutdown
	// stops it gracefully with Stop instead.
	if err := jobs.Start(context.WithoutCancel(ctx)); err != nil {
		return fmt.Errorf("start job queue: %w", err)
	}
	handler := server.New(a.deps)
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
	shutdownErr := srv.Shutdown(shutdownCtx)
	// Then let running jobs finish (they stop taking new ones first).
	if err := jobs.Stop(shutdownCtx); err != nil {
		logger.Warn("background jobs did not stop cleanly", "err", err)
	}
	if shutdownErr != nil {
		return fmt.Errorf("shutdown: %w", shutdownErr)
	}
	logger.Info("stopped")
	return nil
}
