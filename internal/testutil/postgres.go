//go:build integration

// Package testutil starts real infrastructure for integration tests.
// Every file here carries the integration build tag, so `go test ./...`
// never needs Docker.
package testutil

import (
	"context"
	"database/sql"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib" // registers the "pgx" database/sql driver for goose
	"github.com/pressly/goose/v3"
	tcpostgres "github.com/testcontainers/testcontainers-go/modules/postgres"

	"github.com/OksanaChebotarova/PayFlow/internal/platform/postgres"
	"github.com/OksanaChebotarova/PayFlow/migrations"
)

// PostgresImage must match the image pinned in docker-compose.yml.
const PostgresImage = "postgres:17.6-alpine"

// Postgres is a throwaway PostgreSQL started for one test.
type Postgres struct {
	URL  string
	Pool *pgxpool.Pool
}

// NewPostgres starts a PostgreSQL container, applies every migration in
// migrations/, seeds the two merchants (ADR-0010) and returns a connected
// pool. Container and pool are released
// by t.Cleanup.
func NewPostgres(t testing.TB) *Postgres {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()

	ctr, err := tcpostgres.Run(ctx, PostgresImage,
		tcpostgres.WithDatabase("payflow"),
		tcpostgres.WithUsername("payflow"),
		tcpostgres.WithPassword("payflow"),
		tcpostgres.BasicWaitStrategies(),
	)
	if err != nil {
		t.Fatalf("testutil: start postgres: %v", err)
	}
	t.Cleanup(func() {
		if err := ctr.Terminate(context.Background()); err != nil {
			t.Errorf("testutil: terminate postgres: %v", err)
		}
	})

	url, err := ctr.ConnectionString(ctx, "sslmode=disable")
	if err != nil {
		t.Fatalf("testutil: connection string: %v", err)
	}
	if err := MigrateUp(ctx, url); err != nil {
		t.Fatalf("testutil: %v", err)
	}

	pool, err := postgres.NewPool(ctx, url)
	if err != nil {
		t.Fatalf("testutil: %v", err)
	}
	t.Cleanup(pool.Close)
	SeedMerchants(t, pool)
	return &Postgres{URL: url, Pool: pool}
}

// MigrateUp applies all pending migrations to the database at url.
func MigrateUp(ctx context.Context, url string) error {
	return withGoose(url, func(db *sql.DB) error { return goose.UpContext(ctx, db, ".") })
}

// MigrateReset reverts every applied migration on the database at url.
func MigrateReset(ctx context.Context, url string) error {
	return withGoose(url, func(db *sql.DB) error { return goose.ResetContext(ctx, db, ".") })
}

func withGoose(url string, fn func(*sql.DB) error) error {
	db, err := sql.Open("pgx", url)
	if err != nil {
		return err
	}
	defer db.Close()
	goose.SetBaseFS(migrations.FS)
	goose.SetLogger(goose.NopLogger())
	if err := goose.SetDialect("postgres"); err != nil {
		return err
	}
	return fn(db)
}
