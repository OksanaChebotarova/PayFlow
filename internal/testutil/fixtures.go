//go:build integration

package testutil

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/OksanaChebotarova/PayFlow/internal/seed"
)

// The seed merchants (internal/seed/merchants.sql).
var (
	MerchantA = uuid.MustParse("01900000-0000-7000-8000-00000000000a")
	MerchantB = uuid.MustParse("01900000-0000-7000-8000-00000000000b")
)

// SeedMerchants applies the merchants seed fixture; running it twice is a no-op.
func SeedMerchants(t testing.TB, pool *pgxpool.Pool) {
	t.Helper()
	sql, err := seed.FS.ReadFile(seed.MerchantsFile)
	if err != nil {
		t.Fatalf("testutil: read seed: %v", err)
	}
	if _, err := pool.Exec(context.Background(), string(sql)); err != nil {
		t.Fatalf("testutil: apply seed: %v", err)
	}
}

// PaymentFixture overrides InsertPayment's defaults; zero fields keep them.
type PaymentFixture struct {
	ID                uuid.UUID // default: new UUIDv7
	MerchantID        uuid.UUID // default: MerchantA
	Amount            int64     // default: 1000
	Currency          string    // default: "UAH"
	OrderID           string    // default: "order-<uuidv7>"
	Status            string    // default: "processing"
	ProviderReference string    // default: none (NULL)
}

// InsertPayment inserts a payment row directly (no service, no charge job)
// and returns its id.
func InsertPayment(t testing.TB, pool *pgxpool.Pool, f PaymentFixture) uuid.UUID {
	t.Helper()
	if f.ID == uuid.Nil {
		f.ID = newV7(t)
	}
	if f.MerchantID == uuid.Nil {
		f.MerchantID = MerchantA
	}
	if f.Amount == 0 {
		f.Amount = 1000
	}
	if f.Currency == "" {
		f.Currency = "UAH"
	}
	if f.OrderID == "" {
		f.OrderID = "order-" + newV7(t).String()
	}
	if f.Status == "" {
		f.Status = "processing"
	}
	var ref *string
	if f.ProviderReference != "" {
		ref = &f.ProviderReference
	}
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO payments (id, merchant_id, amount, currency, order_id, status, provider_reference)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)`,
		f.ID, f.MerchantID, f.Amount, f.Currency, f.OrderID, f.Status, ref); err != nil {
		t.Fatalf("testutil: insert payment: %v", err)
	}
	return f.ID
}

// JobFixture overrides InsertChargeJob's defaults; zero fields keep them.
type JobFixture struct {
	ID            uuid.UUID     // default: new UUIDv7
	Status        string        // default: "pending"
	Attempts      int           // default: 0
	NextAttemptIn time.Duration // offset from the DB's now(); default 0 (due now)
}

// InsertChargeJob inserts a charge job for paymentID directly and returns its id.
func InsertChargeJob(t testing.TB, pool *pgxpool.Pool, paymentID uuid.UUID, f JobFixture) uuid.UUID {
	t.Helper()
	if f.ID == uuid.Nil {
		f.ID = newV7(t)
	}
	if f.Status == "" {
		f.Status = "pending"
	}
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO jobs (id, kind, payment_id, status, attempts, next_attempt_at)
		 VALUES ($1, 'charge', $2, $3, $4, now() + $5::interval)`,
		f.ID, paymentID, f.Status, f.Attempts, f.NextAttemptIn); err != nil {
		t.Fatalf("testutil: insert charge job: %v", err)
	}
	return f.ID
}

func newV7(t testing.TB) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatalf("testutil: uuid: %v", err)
	}
	return id
}
