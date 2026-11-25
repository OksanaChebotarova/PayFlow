package worker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/provider"
)

// Queue is the job-queue SQL the worker needs (implemented by *Repository).
type Queue interface {
	Begin(ctx context.Context) (pgx.Tx, error)
	ClaimDue(ctx context.Context, tx pgx.Tx) (Job, bool, error)
	Reschedule(ctx context.Context, tx pgx.Tx, jobID uuid.UUID, delay time.Duration) error
	Close(ctx context.Context, tx pgx.Tx, jobID uuid.UUID, status JobStatus) error
}

// Charger delivers one charge request (implemented by *provider.Client).
type Charger interface {
	Charge(ctx context.Context, req provider.ChargeRequest) (provider.Attempt, error)
}

// AcceptanceRecorder stores a provider reference (implemented by *payment.Service).
type AcceptanceRecorder interface {
	RecordAcceptance(ctx context.Context, id uuid.UUID, ref string) (payment.AcceptanceResult, error)
}

// Config tunes the worker loop.
type Config struct {
	PollInterval time.Duration // PAYFLOW_WORKER_POLL_INTERVAL
	RetryDelay   time.Duration // PAYFLOW_WORKER_RETRY_DELAY; fixed, no attempt cap (step 8)
}

// Worker drives charge jobs: claim, deliver, record (SAD §6 Critical flow 2).
type Worker struct {
	queue    Queue
	charger  Charger
	payments AcceptanceRecorder
	log      *slog.Logger
	cfg      Config
}

// New returns a Worker.
func New(queue Queue, charger Charger, payments AcceptanceRecorder, logger *slog.Logger, cfg Config) *Worker {
	return &Worker{queue: queue, charger: charger, payments: payments, log: logger, cfg: cfg}
}

// Run polls for due charge jobs until ctx is done. A due job is followed
// immediately by the next claim; an idle or failed poll waits PollInterval.
func (w *Worker) Run(ctx context.Context) error {
	for {
		processed, err := w.RunOnce(ctx)
		// A failure on a claimed job is logged by RunOnce with its ids.
		if err != nil && !processed && ctx.Err() == nil {
			w.log.ErrorContext(ctx, "charge poll failed", "error", err)
		}
		if processed && err == nil {
			continue
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(w.cfg.PollInterval):
		}
	}
}

// RunOnce handles at most one due charge job in one transaction that holds
// the job row lock across the provider call (ADR-0004). It reports whether a
// job was claimed. On an error the transaction is rolled back. If the
// provider was called, the job is then pushed back by the retry delay in a
// fresh transaction (a repeat delivery is safe, ADR-0006): left due at its
// old time it would stay the oldest due job and block the queue.
func (w *Worker) RunOnce(ctx context.Context) (processed bool, err error) {
	job, claimed, called, err := w.attempt(ctx)
	if err == nil || !claimed {
		return claimed, err
	}
	attrs := []any{"job_id", job.ID, "payment_id", job.PaymentID, "error", err}
	if called && ctx.Err() == nil && !errors.Is(err, context.Canceled) {
		if rerr := w.retryLater(ctx, job.ID); rerr != nil {
			err = errors.Join(err, rerr)
			attrs = append(attrs, "reschedule_error", rerr)
		} else {
			attrs = append(attrs, "retry_in", w.cfg.RetryDelay.String())
		}
	}
	if ctx.Err() == nil {
		w.log.ErrorContext(ctx, "charge attempt failed", attrs...)
	}
	return true, err
}

// retryLater reschedules a job after a failed attempt, in its own transaction.
func (w *Worker) retryLater(ctx context.Context, jobID uuid.UUID) error {
	tx, err := w.queue.Begin(ctx)
	if err != nil {
		return err
	}
	if err := w.queue.Reschedule(ctx, tx, jobID, w.cfg.RetryDelay); err != nil {
		_ = tx.Rollback(context.WithoutCancel(ctx))
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("worker: commit reschedule of job %s: %w", jobID, err)
	}
	return nil
}

// attempt claims and handles one job in one transaction. called reports
// whether the provider was called.
func (w *Worker) attempt(ctx context.Context) (job Job, claimed, called bool, err error) {
	tx, err := w.queue.Begin(ctx)
	if err != nil {
		return Job{}, false, false, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()

	job, ok, err := w.queue.ClaimDue(ctx, tx)
	if err != nil || !ok {
		return Job{}, false, false, err
	}
	if called, err = w.handle(ctx, tx, job); err != nil {
		return job, true, called, err
	}
	if err := tx.Commit(ctx); err != nil {
		return job, true, called, fmt.Errorf("worker: commit job %s: %w", job.ID, err)
	}
	committed = true
	return job, true, called, nil
}

func (w *Worker) handle(ctx context.Context, tx pgx.Tx, job Job) (called bool, err error) {
	if job.PaymentStatus.IsFinal() {
		w.log.InfoContext(ctx, "charge job skipped",
			"reason", "payment_final", "job_id", job.ID, "payment_id", job.PaymentID,
			"payment_status", string(job.PaymentStatus))
		return false, w.queue.Close(ctx, tx, job.ID, JobSkipped)
	}
	return true, w.deliver(ctx, tx, job)
}

// deliver makes one provider call for job and records its result in tx.
func (w *Worker) deliver(ctx context.Context, tx pgx.Tx, job Job) error {
	attempt, err := w.charger.Charge(ctx, provider.ChargeRequest{
		PaymentID: job.PaymentID, Amount: job.Amount, Currency: job.Currency,
	})
	if err != nil {
		return fmt.Errorf("worker: deliver job %s: %w", job.ID, err)
	}
	attrs := []any{
		"job_id", job.ID, "payment_id", job.PaymentID, "attempt", job.Attempts + 1,
		"class", attempt.Class.String(), "amount", job.Amount, "currency", job.Currency,
	}
	if attempt.StatusCode != 0 {
		attrs = append(attrs, "http_status", attempt.StatusCode)
	}
	if attempt.Reason != "" {
		attrs = append(attrs, "reason", attempt.Reason)
	}
	if attempt.ProviderReference != "" {
		attrs = append(attrs, "provider_reference", attempt.ProviderReference)
	}

	switch attempt.Class {
	case provider.Accepted:
		w.log.InfoContext(ctx, "charge attempt", attrs...)
		if _, err := w.payments.RecordAcceptance(ctx, job.PaymentID, attempt.ProviderReference); err != nil {
			return fmt.Errorf("worker: record acceptance of job %s: %w", job.ID, err)
		}
		return w.queue.Close(ctx, tx, job.ID, JobDelivered)
	case provider.Refused:
		w.log.WarnContext(ctx, "charge attempt", attrs...)
		return w.queue.Close(ctx, tx, job.ID, JobRefused)
	case provider.Retryable:
		w.log.WarnContext(ctx, "charge attempt", append(attrs, "retry_in", w.cfg.RetryDelay.String())...)
		return w.queue.Reschedule(ctx, tx, job.ID, w.cfg.RetryDelay)
	default:
		return errors.New("worker: unknown attempt class")
	}
}
