package payment

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/google/uuid"
)

// Store is the persistence the service needs (implemented by *Repository).
type Store interface {
	// Create inserts p and its pending charge job jobID in one transaction.
	Create(ctx context.Context, p Payment, jobID uuid.UUID) (Payment, error)
	// Get reads payment id of merchantID; ErrNotFound when there is none.
	Get(ctx context.Context, id, merchantID uuid.UUID) (Payment, error)
}

// Service is the payment use cases.
type Service struct {
	store Store
	log   *slog.Logger
}

// NewService returns a Service over store, logging to logger.
func NewService(store Store, logger *slog.Logger) *Service {
	return &Service{store: store, log: logger}
}

// Create validates in and records a processing payment of merchantID
// together with exactly one pending charge job (AC-01, AC-15). The merchant
// id comes from the caller's request context, never from the input.
func (s *Service) Create(ctx context.Context, merchantID uuid.UUID, in Input) (Payment, error) {
	if err := in.Validate(); err != nil {
		return Payment{}, err
	}
	paymentID, err := uuid.NewV7()
	if err != nil {
		return Payment{}, fmt.Errorf("%w: payment id: %w", ErrTryAgain, err)
	}
	jobID, err := uuid.NewV7()
	if err != nil {
		return Payment{}, fmt.Errorf("%w: job id: %w", ErrTryAgain, err)
	}
	p, err := s.store.Create(ctx, Payment{
		ID:         paymentID,
		MerchantID: merchantID,
		Amount:     in.Amount,
		Currency:   in.Currency,
		OrderID:    in.OrderID,
		Status:     StatusProcessing,
	}, jobID)
	if err != nil {
		return Payment{}, fmt.Errorf("%w: %w", ErrTryAgain, err)
	}
	s.log.InfoContext(ctx, "payment created",
		"payment_id", p.ID, "merchant_id", p.MerchantID, "job_id", jobID,
		"amount", p.Amount, "currency", p.Currency, "order_id", p.OrderID)
	return p, nil
}

// Get returns merchantID's payment with id rawID. A malformed id, a missing
// payment and another merchant's payment all yield the same ErrNotFound
// (AC-06, AC-08).
func (s *Service) Get(ctx context.Context, merchantID uuid.UUID, rawID string) (Payment, error) {
	id, err := ParseID(rawID)
	if err != nil {
		return Payment{}, err
	}
	return s.store.Get(ctx, id, merchantID)
}

// ParseID parses a payment id in its canonical 36-character form; anything
// else is ErrNotFound.
func ParseID(raw string) (uuid.UUID, error) {
	if len(raw) != 36 {
		return uuid.Nil, ErrNotFound
	}
	id, err := uuid.Parse(raw)
	if err != nil {
		return uuid.Nil, ErrNotFound
	}
	return id, nil
}
