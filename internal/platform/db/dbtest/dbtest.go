// Package dbtest gives tests a real, isolated PostgreSQL database.
//
// Each call to New creates a fresh schema, runs every migration into it and
// drops it when the test ends, so tests can run in parallel without seeing
// each other's data. Tests are skipped when TEST_DATABASE_URL is not set
// (run `make db-up`, which also creates the test database).
package dbtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"bookingapp/internal/platform/db"
)

// New returns a pool connected to a brand-new, fully migrated schema.
func New(t testing.TB) *pgxpool.Pool {
	t.Helper()

	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		t.Skip("TEST_DATABASE_URL not set; run `make db-up` and use the value from .env.example")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	schema := "test_" + randomHex(6)

	admin, err := db.Open(ctx, base, 2)
	if err != nil {
		t.Fatalf("dbtest: connect: %v", err)
	}
	defer admin.Close()
	// Extensions are database-wide and live in public, so create them once here.
	// The lock is for a brand-new database: IF NOT EXISTS alone fails when
	// two test packages create the extension at the same moment. Both
	// statements run in one implicit transaction, which releases it.
	if _, err := admin.Exec(ctx, "SELECT pg_advisory_xact_lock(727001); CREATE EXTENSION IF NOT EXISTS btree_gist"); err != nil {
		t.Fatalf("dbtest: create extension: %v", err)
	}
	if _, err := admin.Exec(ctx, "CREATE SCHEMA "+schema); err != nil {
		t.Fatalf("dbtest: create schema: %v", err)
	}

	pool, err := db.Open(ctx, withSearchPath(t, base, schema), 20)
	if err != nil {
		t.Fatalf("dbtest: connect to schema: %v", err)
	}
	if err := db.Migrate(ctx, pool, "up"); err != nil {
		pool.Close()
		t.Fatalf("dbtest: migrate: %v", err)
	}

	t.Cleanup(func() {
		pool.Close()
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		admin, err := db.Open(ctx, base, 1)
		if err != nil {
			t.Logf("dbtest: cleanup connect: %v", err)
			return
		}
		defer admin.Close()
		if _, err := admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE"); err != nil {
			t.Logf("dbtest: drop schema %s: %v", schema, err)
		}
	})
	return pool
}

func withSearchPath(t testing.TB, raw, schema string) string {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatalf("dbtest: parse TEST_DATABASE_URL: %v", err)
	}
	q := u.Query()
	// Only the test schema, not public: anything unqualified (goose's
	// version table included) must never resolve to public, which CI's
	// migration check leaves fully migrated. Extensions still work from
	// public: default operator classes (btree_gist's) are found without
	// the search_path.
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}

func randomHex(n int) string {
	b := make([]byte, n)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
