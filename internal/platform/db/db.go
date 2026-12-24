// Package db opens the PostgreSQL connection pool and runs migrations.
package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"bookingapp/migrations"
)

// Open creates a connection pool and checks that the database is reachable.
func Open(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	return open(ctx, url, maxConns, nil)
}

// OpenServing is Open for the running app: a statement or an open transaction
// that hangs is ended by the database, so it can't hold a lock (and everyone
// else's bookings) for long. Migrations use Open: they may take longer.
//
// The limits are set with a query, not as startup parameters, which some
// connection poolers refuse.
func OpenServing(ctx context.Context, url string, maxConns int32) (*pgxpool.Pool, error) {
	return open(ctx, url, maxConns, func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET statement_timeout = '30s'; SET idle_in_transaction_session_timeout = '60s'")
		return err
	})
}

func open(ctx context.Context, url string, maxConns int32, afterConnect func(context.Context, *pgx.Conn) error) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, fmt.Errorf("parse DATABASE_URL: %w", err)
	}
	cfg.MaxConns = maxConns
	cfg.AfterConnect = afterConnect
	cfg.MaxConnIdleTime = 5 * time.Minute
	cfg.MaxConnLifetime = time.Hour
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	// Every session works in UTC. Times are converted to the provider's
	// timezone only for display.
	cfg.ConnConfig.RuntimeParams["timezone"] = "UTC"

	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("connect to database: %w", err)
	}
	return pool, nil
}

// Migrate runs a goose command ("up", "down", "status", ...) using the
// migrations embedded in the binary.
func Migrate(ctx context.Context, pool *pgxpool.Pool, command string, args ...string) error {
	sqlDB := stdlib.OpenDBFromPool(pool)
	defer sqlDB.Close()
	return migrate(ctx, sqlDB, command, args...)
}

// gooseMu serializes migrations: goose's command API keeps its settings
// (FS, table name, dialect) in package globals, and parallel tests each
// migrate their own schema through dbtest.New.
var gooseMu sync.Mutex

func migrate(ctx context.Context, sqlDB *sql.DB, command string, args ...string) error {
	gooseMu.Lock()
	defer gooseMu.Unlock()
	goose.SetBaseFS(migrations.FS)
	goose.SetTableName("goose_db_version")
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	// A migration that would hold up live traffic gives up. It changed nothing
	// then, so it is safe to try again.
	for try := 1; ; try++ {
		err := goose.RunContext(ctx, command, sqlDB, ".", args...)
		var pg *pgconn.PgError
		if try == 6 || !errors.As(err, &pg) || (pg.Code != "55P03" && pg.Code != "40P01") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(try) * time.Second):
		}
	}
}
