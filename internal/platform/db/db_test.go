package db_test

import (
	"context"
	"testing"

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
