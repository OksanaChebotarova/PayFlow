// Package webhook handles provider notifications: it parses one, applies its
// outcome through internal/payment, and logs a reason for every notification
// it ignores (SAD §6 Critical flow 3). It never sets the provider reference
// and holds no SQL. Authenticity checks and event deduplication are step 6.
package webhook

import (
	"encoding/json"
	"errors"

	"github.com/google/uuid"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
)

// ErrMalformed means the notification names no well-formed payment id or
// carries an outcome other than succeeded, declined or failed (AC-17).
var ErrMalformed = errors.New("webhook: malformed notification")

// Notification is a provider's report of a charge outcome.
type Notification struct {
	PaymentID uuid.UUID
	Outcome   payment.Status // succeeded, declined or failed
}

// Parse reads a ProviderNotification body. Unknown extra fields are ignored.
// On ErrMalformed the returned Notification still carries the payment id
// when the body named a well-formed one, so it can be logged.
func Parse(body []byte) (Notification, error) {
	var raw struct {
		PaymentID *string `json:"payment_id"`
		Outcome   *string `json:"outcome"`
	}
	if err := json.Unmarshal(body, &raw); err != nil || raw.PaymentID == nil {
		return Notification{}, ErrMalformed
	}
	id, err := uuid.Parse(*raw.PaymentID)
	if err != nil || len(*raw.PaymentID) != 36 {
		return Notification{}, ErrMalformed
	}
	n := Notification{PaymentID: id}
	if raw.Outcome == nil || !payment.Status(*raw.Outcome).IsFinal() {
		return n, ErrMalformed
	}
	n.Outcome = payment.Status(*raw.Outcome)
	return n, nil
}
