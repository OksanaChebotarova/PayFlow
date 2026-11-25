package payment

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/OksanaChebotarova/PayFlow/internal/platform/postgres"
)

// Repository is the SQL for payments (and the charge job inserted with one).
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository returns a Repository over pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Create inserts p and its pending charge job in one transaction, so a
// payment never exists without its charge request (AC-15).
func (r *Repository) Create(ctx context.Context, p Payment, jobID uuid.UUID) (Payment, error) {
	err := postgres.WithTx(ctx, r.pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx,
			`INSERT INTO payments (id, merchant_id, amount, currency, order_id, status)
			 VALUES ($1, $2, $3, $4, $5, $6)
			 RETURNING created_at, updated_at`,
			p.ID, p.MerchantID, p.Amount, p.Currency, p.OrderID, string(p.Status),
		).Scan(&p.CreatedAt, &p.UpdatedAt); err != nil {
			return fmt.Errorf("insert payment: %w", err)
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO jobs (id, kind, payment_id, status) VALUES ($1, 'charge', $2, 'pending')`,
			jobID, p.ID,
		); err != nil {
			return fmt.Errorf("insert charge job: %w", err)
		}
		return nil
	})
	if err != nil {
		// Input was validated in Go (authoritative). A CHECK on payments or a
		// data exception firing here is the backstop refusing the data itself,
		// which a retry cannot fix; anything else means "not recorded".
		if isRejectedData(err) {
			return Payment{}, fmt.Errorf("payment repository: create: %w: %w", ErrStoreRejected, err)
		}
		return Payment{}, fmt.Errorf("payment repository: create: %w", err)
	}
	return p, nil
}

// Get reads payment id scoped to merchantID; a foreign payment and a missing
// one take the same path and both yield ErrNotFound.
func (r *Repository) Get(ctx context.Context, id, merchantID uuid.UUID) (Payment, error) {
	p, err := scanPayment(r.pool.QueryRow(ctx,
		`SELECT `+paymentColumns+` FROM payments WHERE id = $1 AND merchant_id = $2`, id, merchantID))
	if errors.Is(err, pgx.ErrNoRows) {
		return Payment{}, ErrNotFound
	}
	if err != nil {
		return Payment{}, fmt.Errorf("payment repository: get: %w", err)
	}
	return p, nil
}

// ApplyOutcome is the only status write: one UPDATE guarded by
// status = 'processing', so PostgreSQL decides concurrent outcomes inside a
// single statement (ADR-0005). On zero rows it reads the current status to
// tell an already-final payment from an unknown one.
func (r *Repository) ApplyOutcome(ctx context.Context, id uuid.UUID, outcome Status) (Status, bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE payments SET status = $2, updated_at = now() WHERE id = $1 AND status = 'processing'`,
		id, string(outcome))
	if err != nil {
		return "", false, fmt.Errorf("payment repository: apply outcome: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return outcome, true, nil
	}
	var current string
	err = r.pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, id).Scan(&current)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, fmt.Errorf("payment repository: read status: %w", err)
	}
	return Status(current), false, nil
}

// SetProviderReference is the only provider-reference write: set if empty.
// On zero rows it reads the stored reference (or ErrNotFound).
func (r *Repository) SetProviderReference(ctx context.Context, id uuid.UUID, ref string) (string, bool, error) {
	tag, err := r.pool.Exec(ctx,
		`UPDATE payments SET provider_reference = $2, updated_at = now() WHERE id = $1 AND provider_reference IS NULL`,
		id, ref)
	if err != nil {
		return "", false, fmt.Errorf("payment repository: set provider reference: %w", err)
	}
	if tag.RowsAffected() == 1 {
		return ref, true, nil
	}
	var stored string
	err = r.pool.QueryRow(ctx, `SELECT COALESCE(provider_reference, '') FROM payments WHERE id = $1`, id).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, ErrNotFound
	}
	if err != nil {
		return "", false, fmt.Errorf("payment repository: read provider reference: %w", err)
	}
	return stored, false, nil
}

const paymentColumns = `id, merchant_id, amount, currency, order_id, status,
	COALESCE(provider_reference, ''), created_at, updated_at`

func scanPayment(row pgx.Row) (Payment, error) {
	var (
		p      Payment
		status string
	)
	err := row.Scan(&p.ID, &p.MerchantID, &p.Amount, &p.Currency, &p.OrderID, &status,
		&p.ProviderReference, &p.CreatedAt, &p.UpdatedAt)
	p.Status = Status(status)
	return p, err
}

// paymentsChecks are the CHECK constraints on payments that mirror the Go
// input rules (migrations/20261123120100_create_payments.sql).
var paymentsChecks = []string{
	"payments_amount_check", "payments_currency_check", "payments_order_id_check",
	"payments_status_check", "payments_provider_reference_check",
}

// isRejectedData reports whether err is the database refusing the payment's
// data: a payments CHECK or a data exception (SQLSTATE class 22).
func isRejectedData(err error) bool {
	if postgres.IsDataException(err) {
		return true
	}
	for _, c := range paymentsChecks {
		if postgres.IsCheckViolation(err, c) {
			return true
		}
	}
	return false
}
