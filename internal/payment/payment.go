// Package payment owns the payment aggregate: its input rules, the five
// statuses, creation together with the charge job, merchant-scoped reads and
// the only writes of a payment's status and provider reference.
package payment

import (
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
)

// Sentinel errors. Callers match them with errors.Is; only internal/grpcapi
// turns them into gRPC status codes.
var (
	// ErrInvalid marks a create request whose fields break the input rules;
	// the concrete error is a *ValidationError listing every violation.
	ErrInvalid = errors.New("payment: invalid input")
	// ErrNotFound means no payment with that id exists for the merchant
	// (a foreign payment is indistinguishable from a missing one).
	ErrNotFound = errors.New("payment: not found")
	// ErrAlreadyFinal means an outcome arrived for a payment that already has
	// a final status; the status is left unchanged.
	ErrAlreadyFinal = errors.New("payment: already final")
	// ErrTryAgain means the payment could not be recorded together with its
	// charge job; nothing was created and the caller may retry.
	ErrTryAgain = errors.New("payment: could not be recorded, try again")
	// ErrStoreRejected means the database refused the payment's data (a
	// CHECK on payments or a data exception) although Go validation passed;
	// a retry would be refused the same way, so it is not ErrTryAgain.
	ErrStoreRejected = errors.New("payment: rejected by the store")
)

// Status is one of the five payment statuses of the contract.
type Status string

// The five payment statuses. Only step 7 produces StatusUnknown.
const (
	StatusProcessing Status = "processing"
	StatusSucceeded  Status = "succeeded"
	StatusDeclined   Status = "declined"
	StatusFailed     Status = "failed"
	StatusUnknown    Status = "unknown"
)

// IsFinal reports whether s is a final status (succeeded, declined, failed),
// which never changes once reached. Unknown is not final.
func (s Status) IsFinal() bool {
	switch s {
	case StatusSucceeded, StatusDeclined, StatusFailed:
		return true
	default:
		return false
	}
}

// Valid reports whether s is one of the five statuses.
func (s Status) Valid() bool {
	return s == StatusProcessing || s == StatusUnknown || s.IsFinal()
}

// Payment is a merchant's request to collect an amount, and its progress.
type Payment struct {
	ID                uuid.UUID
	MerchantID        uuid.UUID
	Amount            int64 // whole minor units
	Currency          string
	OrderID           string // stored exactly as sent
	Status            Status
	ProviderReference string // empty until the provider's acceptance is recorded
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// Input rules (mirrored by the payments_* CHECK constraints).
const (
	MinAmount       int64 = 1
	MaxAmount       int64 = 99_999_999_999
	MaxOrderIDRunes       = 64
)

// SupportedCurrencies is the exact, case-sensitive set of accepted currencies.
var SupportedCurrencies = []string{"UAH", "USD", "EUR"}

// Field paths and descriptions of the input violations (the proto contract).
const (
	FieldAmount   = "amount"
	FieldCurrency = "currency"
	FieldOrderID  = "order_id"

	amountDescription  = "amount must be a whole number of minor units from 1 to 99999999999"
	orderIDDescription = "order id is required and may be at most 64 characters"
)

var currencyDescription = "currency must be one of " + strings.Join(SupportedCurrencies, ", ")

// Input is what a merchant sends to create a payment.
type Input struct {
	Amount   int64
	Currency string
	OrderID  string
}

// Violation names one invalid field and the rule it breaks.
type Violation struct {
	Field       string
	Description string
}

// ValidationError lists every violation of one Input, in field order. It
// matches ErrInvalid under errors.Is.
type ValidationError struct {
	Violations []Violation
}

func (e *ValidationError) Error() string {
	parts := make([]string, len(e.Violations))
	for i, v := range e.Violations {
		parts[i] = v.Field + ": " + v.Description
	}
	return ErrInvalid.Error() + ": " + strings.Join(parts, "; ")
}

// Is makes errors.Is(err, ErrInvalid) true for a *ValidationError.
func (e *ValidationError) Is(target error) bool { return target == ErrInvalid }

// Validate checks every field and returns a *ValidationError naming all of
// the invalid ones, or nil.
func (in Input) Validate() error {
	var vs []Violation
	if in.Amount < MinAmount || in.Amount > MaxAmount {
		vs = append(vs, Violation{FieldAmount, amountDescription})
	}
	if !slices.Contains(SupportedCurrencies, in.Currency) {
		vs = append(vs, Violation{FieldCurrency, currencyDescription})
	}
	if !validOrderID(in.OrderID) {
		vs = append(vs, Violation{FieldOrderID, orderIDDescription})
	}
	if len(vs) == 0 {
		return nil
	}
	return &ValidationError{Violations: vs}
}

func validOrderID(id string) bool {
	// PostgreSQL text cannot hold a NUL byte, so it could never be stored.
	if utf8.RuneCountInString(id) > MaxOrderIDRunes || strings.ContainsRune(id, 0) {
		return false
	}
	return strings.IndexFunc(id, func(r rune) bool { return !unicode.IsSpace(r) }) >= 0
}
