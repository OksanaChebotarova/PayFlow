package payment

import (
	"context"
	"errors"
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
	// ApplyOutcome sets status to outcome only while the payment is
	// processing; it returns the status after the call and whether it applied.
	ApplyOutcome(ctx context.Context, id uuid.UUID, outcome Status) (Status, bool, error)
	// SetProviderReference stores ref only while none is stored; it returns
	// the stored reference after the call and whether it was set now.
	SetProviderReference(ctx context.Context, id uuid.UUID, ref string) (string, bool, error)
}

// AcceptanceResult is what recording a provider acceptance did.
type AcceptanceResult int

// Acceptance results.
const (
	// AcceptanceStored: the reference was stored now.
	AcceptanceStored AcceptanceResult = iota + 1
	// AcceptanceAlreadyStored: the same reference was already stored (a repeat).
	AcceptanceAlreadyStored
	// AcceptanceConflict: a different reference is stored and was kept (AC-14).
	AcceptanceConflict
)

func (r AcceptanceResult) String() string {
	switch r {
	case AcceptanceStored:
		return "stored"
	case AcceptanceAlreadyStored:
		return "already_stored"
	case AcceptanceConflict:
		return "conflict"
	default:
		return "unknown"
	}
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
	if errors.Is(err, ErrStoreRejected) {
		return Payment{}, fmt.Errorf("payment: create: %w", err)
	}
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

// ApplyOutcome applies a provider-reported final outcome (succeeded,
// declined or failed) to a processing payment in one conditional update, so
// the first final outcome wins (ADR-0005). It returns ErrAlreadyFinal when
// the payment is no longer processing (its row unchanged), ErrNotFound for an
// unknown id and ErrInvalid for a status that is not a provider outcome.
func (s *Service) ApplyOutcome(ctx context.Context, id uuid.UUID, outcome Status) error {
	if !outcome.IsFinal() {
		return fmt.Errorf("%w: %q is not a provider outcome", ErrInvalid, outcome)
	}
	current, applied, err := s.store.ApplyOutcome(ctx, id, outcome)
	if err != nil {
		return err
	}
	if !applied {
		return fmt.Errorf("%w: payment %s is %s", ErrAlreadyFinal, id, current)
	}
	s.log.InfoContext(ctx, "payment outcome applied", "payment_id", id, "status", string(outcome))
	return nil
}

// RecordAcceptance stores the provider reference of an accepted charge
// request if none is stored yet. It never changes the status (AC-10, AC-12b).
// A different reference never replaces the first one; the conflict is logged
// (AC-14).
func (s *Service) RecordAcceptance(ctx context.Context, id uuid.UUID, ref string) (AcceptanceResult, error) {
	if ref == "" {
		return 0, fmt.Errorf("%w: empty provider reference", ErrInvalid)
	}
	stored, set, err := s.store.SetProviderReference(ctx, id, ref)
	switch {
	case err != nil:
		return 0, err
	case set:
		s.log.InfoContext(ctx, "acceptance recorded", "payment_id", id, "provider_reference", ref)
		return AcceptanceStored, nil
	case stored == ref:
		return AcceptanceAlreadyStored, nil
	default:
		s.log.WarnContext(ctx, "provider reference conflict",
			"payment_id", id, "stored_reference", stored, "received_reference", ref)
		return AcceptanceConflict, nil
	}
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
