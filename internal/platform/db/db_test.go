package db_test

import (
	"context"
	"testing"
	"time"

	"bookingapp/internal/platform/db"
	"bookingapp/internal/platform/db/dbtest"
	"bookingapp/internal/store"
)

// TestMigrationsRoundTrip checks every migration can be applied, rolled back
// and applied again, and that sqlc queries run against the result.
func TestMigrationsRoundTrip(t *testing.T) {
	pool := dbtest.New(t) // already migrated up
	ctx := context.Background()

	if err := db.Migrate(ctx, pool, "reset"); err != nil {
		t.Fatalf("migrate reset (all downs): %v", err)
	}
	if err := db.Migrate(ctx, pool, "up"); err != nil {
		t.Fatalf("migrate up again: %v", err)
	}

	ok, err := store.New(pool).Ping(ctx)
	if err != nil || ok != 1 {
		t.Fatalf("ping query: got %d, %v", ok, err)
	}
}

func TestSessionsUseUTC(t *testing.T) {
	pool := dbtest.New(t)
	var tz string
	if err := pool.QueryRow(context.Background(), "SHOW timezone").Scan(&tz); err != nil {
		t.Fatal(err)
	}
	if tz != "UTC" {
		t.Fatalf("session timezone = %q, want UTC", tz)
	}
}

// A migration waits its turn for a busy table instead of failing for good.
func TestMigrateRetriesWhenBusy(t *testing.T) {
	t.Parallel()
	pool := dbtest.New(t)
	ctx := t.Context()
	if err := db.Migrate(ctx, pool, "down"); err != nil { // back to before the last one
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `LOCK TABLE bookings IN ROW EXCLUSIVE MODE`); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- db.Migrate(ctx, pool, "up") }()
	time.Sleep(5 * time.Second) // longer than its lock_timeout
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Errorf("gave up: %v", err)
	}
}
