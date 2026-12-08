package webhook

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/google/uuid"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
)

// ErrNotRecorded means the notification's effect could not be recorded; the
// transport must not acknowledge it, so the provider delivers it again (AC-09b).
var ErrNotRecorded = errors.New("webhook: notification effect not recorded")

// OutcomeApplier applies a final outcome (implemented by *payment.Service).
type OutcomeApplier interface {
	ApplyOutcome(ctx context.Context, id uuid.UUID, outcome payment.Status) error
}

// Result is what handling one notification did. Every result is acknowledged.
type Result int

// Results.
const (
	Applied Result = iota + 1
	IgnoredMalformed
	IgnoredUnknownPayment
	IgnoredAlreadyFinal
)

func (r Result) String() string {
	switch r {
	case Applied:
		return "applied"
	case IgnoredMalformed:
		return "malformed"
	case IgnoredUnknownPayment:
		return "unknown_payment"
	case IgnoredAlreadyFinal:
		return "already_final"
	default:
		return "unknown"
	}
}

// Service handles provider notifications.
type Service struct {
	payments OutcomeApplier
	log      *slog.Logger
}

// NewService returns a Service applying outcomes through payments.
func NewService(payments OutcomeApplier, logger *slog.Logger) *Service {
	return &Service{payments: payments, log: logger}
}

// Handle parses body and applies its outcome. It writes exactly one log entry
// for an applied or ignored notification. An error (always ErrNotRecorded)
// means nothing was recorded and the notification must not be acknowledged.
func (s *Service) Handle(ctx context.Context, body []byte) (Result, error) {
	n, err := Parse(body)
	if err != nil {
		attrs := []any{"event", "notification_ignored", "reason", IgnoredMalformed.String()}
		if n.PaymentID != uuid.Nil {
			attrs = append(attrs, "payment_id", n.PaymentID)
		}
		s.log.InfoContext(ctx, "malformed notification ignored", attrs...)
		return IgnoredMalformed, nil
	}

	err = s.payments.ApplyOutcome(ctx, n.PaymentID, n.Outcome)
	switch {
	case err == nil:
		s.log.InfoContext(ctx, "notification applied",
			"event", "notification_applied", "payment_id", n.PaymentID, "outcome", string(n.Outcome))
		return Applied, nil
	case errors.Is(err, payment.ErrNotFound):
		s.log.InfoContext(ctx, "notification for unknown payment ignored",
			"event", "notification_ignored", "reason", IgnoredUnknownPayment.String(),
			"payment_id", n.PaymentID, "outcome", string(n.Outcome))
		return IgnoredUnknownPayment, nil
	case errors.Is(err, payment.ErrAlreadyFinal):
		s.log.InfoContext(ctx, "notification for final payment ignored",
			"event", "notification_ignored", "reason", IgnoredAlreadyFinal.String(),
			"payment_id", n.PaymentID, "outcome", string(n.Outcome))
		return IgnoredAlreadyFinal, nil
	default:
		return 0, fmt.Errorf("%w: payment %s: %w", ErrNotRecorded, n.PaymentID, err)
	}
}
