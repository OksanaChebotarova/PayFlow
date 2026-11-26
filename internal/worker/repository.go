// Package worker claims due charge jobs from PostgreSQL and delivers them to
// the provider (ADR-0004). It owns the queue SQL on jobs; every change of a
// payment goes through internal/payment.
package worker

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
)

// JobStatus is a closed state of a charge job.
type JobStatus string

// Closed job states; a closed job is never claimed again in this step.
const (
	JobDelivered JobStatus = "delivered" // accepted by the provider
	JobSkipped   JobStatus = "skipped"   // payment already final (AC-18)
	JobRefused   JobStatus = "refused"   // provider refused it as invalid (4xx)
)

// Job is a claimed charge job and what delivering it needs.
type Job struct {
	ID            uuid.UUID
	PaymentID     uuid.UUID
	Amount        int64
	Currency      string
	Attempts      int            // attempts before this one
	PaymentStatus payment.Status // read without a lock (AC-18 pre-check)
}

// ClaimSQL claims one due charge job, oldest due first, skipping rows other
// workers hold (served by jobs_due_idx).
const ClaimSQL = `SELECT id, payment_id, attempts FROM jobs
WHERE kind = 'charge' AND status = 'pending' AND next_attempt_at <= now()
ORDER BY next_attempt_at
LIMIT 1
FOR UPDATE SKIP LOCKED`

// Repository is the queue SQL. Every method but RetryAfterFailure runs in the
// caller's transaction, which holds the job row lock across the provider call.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository returns a Repository over pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Begin starts the transaction one delivery attempt runs in.
func (r *Repository) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("worker repository: begin: %w", err)
	}
	return tx, nil
}

// ClaimDue locks one due charge job in tx and reads its payment; ok is false
// when no job is due.
func (r *Repository) ClaimDue(ctx context.Context, tx pgx.Tx) (Job, bool, error) {
	var job Job
	err := tx.QueryRow(ctx, ClaimSQL).Scan(&job.ID, &job.PaymentID, &job.Attempts)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, fmt.Errorf("worker repository: claim: %w", err)
	}
	var status string
	if err := tx.QueryRow(ctx,
		`SELECT amount, currency, status FROM payments WHERE id = $1`, job.PaymentID,
	).Scan(&job.Amount, &job.Currency, &status); err != nil {
		return Job{}, false, fmt.Errorf("worker repository: read payment %s: %w", job.PaymentID, err)
	}
	job.PaymentStatus = payment.Status(status)
	return job, true, nil
}

// Reschedule counts a retryable attempt and makes the job due again delay
// after the attempt ended, on the database clock. It uses clock_timestamp(),
// not now(): now() is the start of the claim transaction, which opened before
// the provider call, so a slow attempt (no reply in time) would eat the delay.
func (r *Repository) Reschedule(ctx context.Context, tx pgx.Tx, jobID uuid.UUID, delay time.Duration) error {
	if _, err := tx.Exec(ctx,
		`UPDATE jobs SET attempts = attempts + 1, next_attempt_at = clock_timestamp() + $2::interval, updated_at = now()
		 WHERE id = $1`, jobID, delay); err != nil {
		return fmt.Errorf("worker repository: reschedule %s: %w", jobID, err)
	}
	return nil
}

// RetryAfterFailure pushes a job back by delay after an attempt that failed
// after the provider call and was rolled back. It runs on its own, outside
// any claim transaction, and touches the job only while it is still pending,
// due and unlocked: SKIP LOCKED means it never waits on another worker that
// claimed the job meanwhile, and the due check leaves a job alone that a
// commit whose answer was lost already rescheduled. ok is false when the job
// was left alone.
func (r *Repository) RetryAfterFailure(ctx context.Context, jobID uuid.UUID, delay time.Duration) (bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE jobs SET attempts = attempts + 1, next_attempt_at = clock_timestamp() + $2::interval, updated_at = now()
		 WHERE id = (SELECT id FROM jobs
		             WHERE id = $1 AND status = 'pending' AND next_attempt_at <= now()
		             FOR UPDATE SKIP LOCKED)`, jobID, delay)
	if err != nil {
		return false, fmt.Errorf("worker repository: retry %s after failure: %w", jobID, err)
	}
	return tag.RowsAffected() == 1, nil
}

// Close moves the job to a closed status. Delivered and refused count the
// attempt that happened; skipped made none.
func (r *Repository) Close(ctx context.Context, tx pgx.Tx, jobID uuid.UUID, status JobStatus) error {
	attempted := 1
	if status == JobSkipped {
		attempted = 0
	}
	if _, err := tx.Exec(ctx,
		`UPDATE jobs SET status = $2, attempts = attempts + $3, updated_at = now() WHERE id = $1`,
		jobID, string(status), attempted); err != nil {
		return fmt.Errorf("worker repository: close %s as %s: %w", jobID, status, err)
	}
	return nil
}
