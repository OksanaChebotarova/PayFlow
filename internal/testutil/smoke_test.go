//go:build integration

package testutil

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/OksanaChebotarova/PayFlow/internal/platform/postgres"
)

// TestSkeletonSmoke is the scaffold's anchor: a real PostgreSQL starts, every
// migration applies and reverts and re-applies, and the platform helpers work
// against it.
func TestSkeletonSmoke(t *testing.T) {
	db := NewPostgres(t)
	ctx := context.Background()

	if err := db.Pool.Ping(ctx); err != nil {
		t.Fatalf("ping: %v", err)
	}

	var applied int
	if err := db.Pool.QueryRow(ctx,
		`SELECT count(*) FROM goose_db_version WHERE version_id > 0 AND is_applied`).Scan(&applied); err != nil {
		t.Fatalf("read goose version table: %v", err)
	}
	if applied == 0 {
		t.Fatal("no migrations recorded as applied")
	}

	if err := MigrateReset(ctx, db.URL); err != nil {
		t.Fatalf("revert all migrations: %v", err)
	}
	if err := MigrateUp(ctx, db.URL); err != nil {
		t.Fatalf("re-apply migrations: %v", err)
	}

	t.Run("WithTx commits", func(t *testing.T) {
		mustExec(t, db, `CREATE TABLE smoke_commit (id int PRIMARY KEY)`)
		err := postgres.WithTx(ctx, db.Pool, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO smoke_commit VALUES (1)`)
			return err
		})
		if err != nil {
			t.Fatalf("WithTx: %v", err)
		}
		var n int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM smoke_commit`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("rows after commit = %d (%v), want 1", n, err)
		}
	})

	t.Run("WithTx rolls back and maps unique violation", func(t *testing.T) {
		mustExec(t, db, `CREATE TABLE smoke_unique (id int CONSTRAINT smoke_unique_pk PRIMARY KEY)`)
		mustExec(t, db, `INSERT INTO smoke_unique VALUES (1)`)
		sentinel := errors.New("stop")
		err := postgres.WithTx(ctx, db.Pool, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `INSERT INTO smoke_unique VALUES (2)`); err != nil {
				return err
			}
			return sentinel
		})
		if !errors.Is(err, sentinel) {
			t.Fatalf("WithTx err = %v, want sentinel", err)
		}
		var n int
		if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM smoke_unique`).Scan(&n); err != nil || n != 1 {
			t.Fatalf("rows after rollback = %d (%v), want 1", n, err)
		}
		_, err = db.Pool.Exec(ctx, `INSERT INTO smoke_unique VALUES (1)`)
		if !postgres.IsUniqueViolation(err, "smoke_unique_pk") {
			t.Fatalf("duplicate insert err = %v, want unique violation on smoke_unique_pk", err)
		}
	})
}

func mustExec(t *testing.T, db *Postgres, sql string) {
	t.Helper()
	if _, err := db.Pool.Exec(context.Background(), sql); err != nil {
		t.Fatalf("exec %q: %v", sql, err)
	}
}
