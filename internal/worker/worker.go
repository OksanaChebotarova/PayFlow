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
		if err != nil && ctx.Err() == nil {
			w.log.ErrorContext(ctx, "charge attempt failed", "error", err)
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
// job was claimed. On an error the transaction is rolled back, so the job is
// due again and a repeat delivery is safe (ADR-0006).
func (w *Worker) RunOnce(ctx context.Context) (processed bool, err error) {
	tx, err := w.queue.Begin(ctx)
	if err != nil {
		return false, err
	}
	committed := false
	defer func() {
		if !committed {
			_ = tx.Rollback(context.WithoutCancel(ctx))
		}
	}()

	job, ok, err := w.queue.ClaimDue(ctx, tx)
	if err != nil || !ok {
		return false, err
	}
	if err := w.handle(ctx, tx, job); err != nil {
		return true, err
	}
	if err := tx.Commit(ctx); err != nil {
		return true, fmt.Errorf("worker: commit job %s: %w", job.ID, err)
	}
	committed = true
	return true, nil
}

func (w *Worker) handle(ctx context.Context, tx pgx.Tx, job Job) error {
	if job.PaymentStatus.IsFinal() {
		w.log.InfoContext(ctx, "charge job skipped",
			"reason", "payment_final", "job_id", job.ID, "payment_id", job.PaymentID,
			"payment_status", string(job.PaymentStatus))
		return w.queue.Close(ctx, tx, job.ID, JobSkipped)
	}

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
