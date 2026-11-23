// Package merchant owns the pre-provisioned merchants (read-only in this
// step; rows come from the seed fixture, ADR-0010).
package merchant

import (
	"errors"

	"github.com/google/uuid"
)

// ErrUnknownMerchant means no pre-provisioned merchant has the identifier.
var ErrUnknownMerchant = errors.New("merchant: unknown merchant")

// Merchant is a business that creates payments through PayFlow.
type Merchant struct {
	ID   uuid.UUID
	Name string
}
