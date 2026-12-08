//go:build integration

package worker_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
	"github.com/OksanaChebotarova/PayFlow/internal/worker"
)

type jobRow struct {
	status   string
	attempts int
	dueIn    time.Duration // next_attempt_at - now()
}

func readJob(t *testing.T, db *testutil.Postgres, id uuid.UUID) jobRow {
	t.Helper()
	var r jobRow
	var secs float64
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT status, attempts, EXTRACT(EPOCH FROM next_attempt_at - now()) FROM jobs WHERE id = $1`, id).
		Scan(&r.status, &r.attempts, &secs); err != nil {
		t.Fatalf("read job: %v", err)
	}
	r.dueIn = time.Duration(secs * float64(time.Second))
	return r
}

func begin(t *testing.T, db *testutil.Postgres) pgx.Tx {
	t.Helper()
	tx, err := db.Pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

// clearJobs closes every job so a subtest sees only its own.
func clearJobs(t *testing.T, db *testutil.Postgres) {
	t.Helper()
	if _, err := db.Pool.Exec(context.Background(), `UPDATE jobs SET status = 'delivered' WHERE status = 'pending'`); err != nil {
		t.Fatal(err)
	}
}

func TestQueue(t *testing.T) {
	db := testutil.NewPostgres(t)
	repo := worker.NewRepository(db.Pool)
	ctx := context.Background()

	t.Run("claims the due job with its payment, oldest due first", func(t *testing.T) {
		clearJobs(t, db)
		p1 := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{Amount: 77, Currency: "USD"})
		p2 := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		older := testutil.InsertChargeJob(t, db.Pool, p1, testutil.JobFixture{Attempts: 2, NextAttemptIn: -time.Minute})
		testutil.InsertChargeJob(t, db.Pool, p2, testutil.JobFixture{NextAttemptIn: -time.Second})

		tx := begin(t, db)
		job, ok, err := repo.ClaimDue(ctx, tx)
		if err != nil || !ok {
			t.Fatalf("ClaimDue = %v, %v", ok, err)
		}
		want := worker.Job{ID: older, PaymentID: p1, Amount: 77, Currency: "USD", Attempts: 2, PaymentStatus: payment.StatusProcessing}
		if job != want {
			t.Fatalf("job = %+v, want %+v", job, want)
		}
	})

	t.Run("future and closed jobs are not claimed", func(t *testing.T) {
		clearJobs(t, db)
		testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{NextAttemptIn: time.Minute})
		for _, st := range []string{"delivered", "skipped", "refused"} {
			testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{Status: st, NextAttemptIn: -time.Minute})
		}
		_, ok, err := repo.ClaimDue(ctx, begin(t, db))
		if err != nil || ok {
			t.Fatalf("ClaimDue = %v, %v; want nothing due", ok, err)
		}
	})

	t.Run("concurrent claims of one due job: one wins (SKIP LOCKED)", func(t *testing.T) {
		clearJobs(t, db)
		testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{})
		_, ok1, err1 := repo.ClaimDue(ctx, begin(t, db))
		_, ok2, err2 := repo.ClaimDue(ctx, begin(t, db))
		if err1 != nil || err2 != nil || !ok1 || ok2 {
			t.Fatalf("claims = (%v,%v) (%v,%v), want exactly the first", ok1, err1, ok2, err2)
		}
	})

	t.Run("rolled-back claim leaves the job pending and due", func(t *testing.T) {
		clearJobs(t, db)
		id := testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{Attempts: 1})
		tx := begin(t, db)
		if _, ok, err := repo.ClaimDue(ctx, tx); !ok || err != nil {
			t.Fatalf("claim: %v %v", ok, err)
		}
		if err := repo.Reschedule(ctx, tx, id, 2*time.Second); err != nil {
			t.Fatal(err)
		}
		_ = tx.Rollback(ctx)
		if got := readJob(t, db, id); got.status != "pending" || got.attempts != 1 || got.dueIn > 0 {
			t.Fatalf("after rollback = %+v", got)
		}
	})

	t.Run("final payment is returned with its status", func(t *testing.T) {
		clearJobs(t, db)
		p := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{Status: "succeeded"})
		testutil.InsertChargeJob(t, db.Pool, p, testutil.JobFixture{})
		job, ok, err := repo.ClaimDue(ctx, begin(t, db))
		if err != nil || !ok || job.PaymentStatus != payment.StatusSucceeded {
			t.Fatalf("claim = %+v %v %v", job, ok, err)
		}
	})

	t.Run("reschedule counts the attempt and waits the delay from the DB clock", func(t *testing.T) {
		clearJobs(t, db)
		id := testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{Attempts: 3})
		tx := begin(t, db)
		if _, _, err := repo.ClaimDue(ctx, tx); err != nil {
			t.Fatal(err)
		}
		if err := repo.Reschedule(ctx, tx, id, 2*time.Second); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		got := readJob(t, db, id)
		if got.status != "pending" || got.attempts != 4 || got.dueIn < 1500*time.Millisecond || got.dueIn > 2*time.Second {
			t.Fatalf("after reschedule = %+v", got)
		}
		if _, ok, _ := repo.ClaimDue(ctx, begin(t, db)); ok {
			t.Fatal("rescheduled job claimed before its delay")
		}
	})

	t.Run("retry delay counts from the end of a slow attempt, not the claim", func(t *testing.T) {
		clearJobs(t, db)
		id := testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{})
		tx := begin(t, db)
		if _, _, err := repo.ClaimDue(ctx, tx); err != nil {
			t.Fatal(err)
		}
		// The provider call takes 1.5 s while the claim transaction is open.
		if _, err := tx.Exec(ctx, `SELECT pg_sleep(1.5)`); err != nil {
			t.Fatal(err)
		}
		if err := repo.Reschedule(ctx, tx, id, 2*time.Second); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
		if got := readJob(t, db, id); got.dueIn < 1800*time.Millisecond {
			t.Fatalf("next attempt due in %v after the attempt ended, want ≈ 2s (SAD §6)", got.dueIn)
		}
	})

	// After a failed attempt the claim transaction is rolled back, so the job
	// is due and unlocked again; another worker may hold or close it before
	// the retry lands (review N7).
	t.Run("retry after failure reschedules a due pending job", func(t *testing.T) {
		clearJobs(t, db)
		id := testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{Attempts: 1})
		ok, err := repo.RetryAfterFailure(ctx, id, 2*time.Second)
		if err != nil || !ok {
			t.Fatalf("RetryAfterFailure = %v, %v; want rescheduled", ok, err)
		}
		if got := readJob(t, db, id); got.status != "pending" || got.attempts != 2 || got.dueIn < 1500*time.Millisecond || got.dueIn > 2*time.Second {
			t.Fatalf("after retry = %+v", got)
		}
	})

	t.Run("retry after failure does not wait on a job another worker holds", func(t *testing.T) {
		clearJobs(t, db)
		id := testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{Attempts: 1})
		other := begin(t, db)
		if _, ok, err := repo.ClaimDue(ctx, other); !ok || err != nil {
			t.Fatalf("other worker's claim: %v %v", ok, err)
		}
		short, cancel := context.WithTimeout(ctx, time.Second)
		defer cancel()
		ok, err := repo.RetryAfterFailure(short, id, 2*time.Second)
		if err != nil || ok {
			t.Fatalf("RetryAfterFailure = %v, %v; want skipped at once, not a wait on the row lock", ok, err)
		}
		_ = other.Rollback(ctx)
		if got := readJob(t, db, id); got.attempts != 1 || got.dueIn > 0 {
			t.Fatalf("held job changed: %+v", got)
		}
	})

	t.Run("retry after failure leaves closed and already rescheduled jobs alone", func(t *testing.T) {
		clearJobs(t, db)
		for _, f := range []testutil.JobFixture{
			{Status: "delivered", Attempts: 1, NextAttemptIn: -time.Minute},
			{Status: "refused", Attempts: 1, NextAttemptIn: -time.Minute},
			{Attempts: 1, NextAttemptIn: time.Minute}, // rescheduled by a commit the client saw fail
		} {
			id := testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), f)
			before := readJob(t, db, id)
			ok, err := repo.RetryAfterFailure(ctx, id, 2*time.Second)
			if err != nil || ok {
				t.Fatalf("%+v: RetryAfterFailure = %v, %v; want skipped", f, ok, err)
			}
			if got := readJob(t, db, id); got.status != before.status || got.attempts != before.attempts {
				t.Fatalf("%+v: job changed to %+v", f, got)
			}
		}
	})

	t.Run("close sets a closed status; skipped does not count an attempt", func(t *testing.T) {
		for _, tc := range []struct {
			status       worker.JobStatus
			wantAttempts int
		}{
			{worker.JobDelivered, 1}, {worker.JobRefused, 1}, {worker.JobSkipped, 0},
		} {
			clearJobs(t, db)
			id := testutil.InsertChargeJob(t, db.Pool, testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{}), testutil.JobFixture{})
			tx := begin(t, db)
			if _, _, err := repo.ClaimDue(ctx, tx); err != nil {
				t.Fatal(err)
			}
			if err := repo.Close(ctx, tx, id, tc.status); err != nil {
				t.Fatalf("Close(%s): %v", tc.status, err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			if got := readJob(t, db, id); got.status != string(tc.status) || got.attempts != tc.wantAttempts {
				t.Fatalf("closed %s = %+v", tc.status, got)
			}
			if _, ok, _ := repo.ClaimDue(ctx, begin(t, db)); ok {
				t.Fatalf("%s job claimed again", tc.status)
			}
		}
	})

	t.Run("claim plan uses jobs_due_idx", func(t *testing.T) {
		tx := begin(t, db)
		if _, err := tx.Exec(ctx, `SET LOCAL enable_seqscan = off`); err != nil {
			t.Fatal(err)
		}
		rows, err := tx.Query(ctx, `EXPLAIN `+worker.ClaimSQL)
		if err != nil {
			t.Fatal(err)
		}
		var plan strings.Builder
		for rows.Next() {
			var line string
			_ = rows.Scan(&line)
			plan.WriteString(line + "\n")
		}
		rows.Close()
		if !strings.Contains(plan.String(), "jobs_due_idx") {
			t.Fatalf("plan does not use jobs_due_idx:\n%s", plan.String())
		}
	})
}
