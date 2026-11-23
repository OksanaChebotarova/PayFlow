//go:build integration

package testutil

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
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

// TestFixtures proves every integration DB holds exactly the two seed
// merchants, the seed is idempotent, and the row builders' defaults round-trip.
func TestFixtures(t *testing.T) {
	db := NewPostgres(t)
	ctx := context.Background()

	countMerchants := func() int {
		t.Helper()
		var n int
		if err := db.Pool.QueryRow(ctx,
			`SELECT count(*) FROM merchants WHERE id IN ($1, $2)`, MerchantA, MerchantB).Scan(&n); err != nil {
			t.Fatalf("count merchants: %v", err)
		}
		return n
	}
	if n := countMerchants(); n != 2 {
		t.Fatalf("seed merchants after NewPostgres = %d, want 2", n)
	}
	SeedMerchants(t, db.Pool)
	var total int
	if err := db.Pool.QueryRow(ctx, `SELECT count(*) FROM merchants`).Scan(&total); err != nil || total != 2 {
		t.Fatalf("merchants after second seed = %d (%v), want 2", total, err)
	}

	p := InsertPayment(t, db.Pool, PaymentFixture{})
	var (
		merchant          uuid.UUID
		amount            int64
		currency, orderID string
		status            string
		providerReference *string
	)
	if err := db.Pool.QueryRow(ctx,
		`SELECT merchant_id, amount, currency, order_id, status, provider_reference FROM payments WHERE id = $1`, p).
		Scan(&merchant, &amount, &currency, &orderID, &status, &providerReference); err != nil {
		t.Fatalf("read payment: %v", err)
	}
	if merchant != MerchantA || amount != 1000 || currency != "UAH" || status != "processing" || providerReference != nil {
		t.Fatalf("payment defaults = %x %d %s %s %v", merchant, amount, currency, status, providerReference)
	}
	if len(orderID) <= len("order-") || orderID[:len("order-")] != "order-" {
		t.Fatalf("order_id = %q, want order-<uuid>", orderID)
	}

	final := InsertPayment(t, db.Pool, PaymentFixture{
		MerchantID: MerchantB, Status: "succeeded", ProviderReference: "ref-x", Amount: 5, Currency: "EUR", OrderID: "o-b",
	})
	if err := db.Pool.QueryRow(ctx,
		`SELECT merchant_id, status, provider_reference FROM payments WHERE id = $1`, final).
		Scan(&merchant, &status, &providerReference); err != nil {
		t.Fatalf("read final payment: %v", err)
	}
	if merchant != MerchantB || status != "succeeded" || providerReference == nil || *providerReference != "ref-x" {
		t.Fatalf("override payment = %x %s %v", merchant, status, providerReference)
	}

	job := InsertChargeJob(t, db.Pool, p, JobFixture{})
	var (
		kind, jobStatus string
		attempts        int
		due             bool
	)
	if err := db.Pool.QueryRow(ctx,
		`SELECT kind, status, attempts, next_attempt_at <= now() FROM jobs WHERE id = $1 AND payment_id = $2`, job, p).
		Scan(&kind, &jobStatus, &attempts, &due); err != nil {
		t.Fatalf("read job: %v", err)
	}
	if kind != "charge" || jobStatus != "pending" || attempts != 0 || !due {
		t.Fatalf("job defaults = %s %s %d due=%v", kind, jobStatus, attempts, due)
	}

	later := InsertChargeJob(t, db.Pool, final, JobFixture{Status: "delivered", Attempts: 3, NextAttemptIn: time.Hour})
	if err := db.Pool.QueryRow(ctx,
		`SELECT status, attempts, next_attempt_at > now() + interval '59 minutes' FROM jobs WHERE id = $1`, later).
		Scan(&jobStatus, &attempts, &due); err != nil {
		t.Fatalf("read override job: %v", err)
	}
	if jobStatus != "delivered" || attempts != 3 || !due {
		t.Fatalf("override job = %s %d future=%v", jobStatus, attempts, due)
	}
}
