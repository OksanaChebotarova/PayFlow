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
		// Input was validated in Go (authoritative); a CHECK firing here is a
		// backstop, so any failure is reported as "not recorded".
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
