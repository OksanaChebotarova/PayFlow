package merchant

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Repository looks merchants up in PostgreSQL.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository returns a Repository over pool.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

// Get returns the merchant with id, or ErrUnknownMerchant.
func (r *Repository) Get(ctx context.Context, id uuid.UUID) (Merchant, error) {
	m := Merchant{ID: id}
	err := r.pool.QueryRow(ctx, `SELECT name FROM merchants WHERE id = $1`, id).Scan(&m.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return Merchant{}, ErrUnknownMerchant
	}
	if err != nil {
		return Merchant{}, fmt.Errorf("merchant repository: get: %w", err)
	}
	return m, nil
}
