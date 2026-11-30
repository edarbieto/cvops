// Package dbtest provides a migrated, isolated database for integration tests.
//
// Tests are skipped when TEST_DATABASE_URL is unset or unreachable, unless
// CVOPS_REQUIRE_DB=1 (CI), in which case they fail.
package dbtest

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"math/rand/v2"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/edarbieto/cvops/apps/api/internal/db"
)

// New creates a fresh database for this test, applies migrations and drops it on cleanup.
func New(t *testing.T) *pgxpool.Pool {
	t.Helper()
	base := os.Getenv("TEST_DATABASE_URL")
	if base == "" {
		if os.Getenv("CVOPS_REQUIRE_DB") == "1" {
			t.Fatal("TEST_DATABASE_URL is required (CVOPS_REQUIRE_DB=1)")
		}
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()

	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		if os.Getenv("CVOPS_REQUIRE_DB") == "1" {
			t.Fatalf("connect: %v", err)
		}
		t.Skipf("database unreachable (start it with `make dev`): %v", err)
	}
	name := fmt.Sprintf("cvops_test_%d", rand.Uint64())
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatalf("create database: %v", err)
	}

	u, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	u.Path = "/" + name
	pool, err := db.Open(ctx, u.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		pool.Close()
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})

	if err := db.Migrate(ctx, pool, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatal(err)
	}
	return pool
}
