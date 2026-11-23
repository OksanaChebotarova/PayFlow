//go:build integration

package testutil

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/OksanaChebotarova/PayFlow/internal/platform/postgres"
)

// TestSchemaConstraints proves the walking-payment-path tables carry their
// invariants as named DB constraints (data-model.md §Entities).
func TestSchemaConstraints(t *testing.T) {
	db := NewPostgres(t)
	ctx := context.Background()

	merchantID := uuid.Must(uuid.NewV7())
	if _, err := db.Pool.Exec(ctx,
		`INSERT INTO merchants (id, name) VALUES ($1, 'Schema Test Merchant') ON CONFLICT (id) DO NOTHING`,
		merchantID); err != nil {
		t.Fatalf("insert merchant: %v", err)
	}

	insertPayment := func(amount int64, currency, orderID string) (uuid.UUID, error) {
		id := uuid.Must(uuid.NewV7())
		_, err := db.Pool.Exec(ctx,
			`INSERT INTO payments (id, merchant_id, amount, currency, order_id, status)
			 VALUES ($1, $2, $3, $4, $5, 'processing')`,
			id, merchantID, amount, currency, orderID)
		return id, err
	}

	checkCases := []struct {
		name       string
		amount     int64
		currency   string
		orderID    string
		constraint string
	}{
		{"amount zero", 0, "UAH", "o-1", "payments_amount_check"},
		{"amount negative", -5, "UAH", "o-1", "payments_amount_check"},
		{"amount above max", 100_000_000_000, "UAH", "o-1", "payments_amount_check"},
		{"lower-case currency", 1, "uah", "o-1", "payments_currency_check"},
		{"unknown currency", 1, "GBP", "o-1", "payments_currency_check"},
		{"empty order id", 1, "UAH", "", "payments_order_id_check"},
		{"whitespace order id", 1, "UAH", "    ", "payments_order_id_check"},
		{"65 code point order id", 1, "UAH", strings.Repeat("я", 65), "payments_order_id_check"},
	}
	for _, tc := range checkCases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := insertPayment(tc.amount, tc.currency, tc.orderID)
			if !postgres.IsCheckViolation(err, tc.constraint) {
				t.Fatalf("insert err = %v, want check violation on %s", err, tc.constraint)
			}
		})
	}

	t.Run("64 Cyrillic code points accepted and stored as sent", func(t *testing.T) {
		orderID := strings.Repeat("я", 64)
		id, err := insertPayment(99_999_999_999, "EUR", orderID)
		if err != nil {
			t.Fatalf("insert: %v", err)
		}
		var got string
		if err := db.Pool.QueryRow(ctx, `SELECT order_id FROM payments WHERE id = $1`, id).Scan(&got); err != nil {
			t.Fatalf("read back: %v", err)
		}
		if got != orderID {
			t.Fatalf("order_id = %q, want %q", got, orderID)
		}
	})

	t.Run("unknown payment status rejected", func(t *testing.T) {
		_, err := db.Pool.Exec(ctx,
			`INSERT INTO payments (id, merchant_id, amount, currency, order_id, status)
			 VALUES ($1, $2, 1, 'UAH', 'o', 'pending')`, uuid.Must(uuid.NewV7()), merchantID)
		if !postgres.IsCheckViolation(err, "payments_status_check") {
			t.Fatalf("err = %v, want payments_status_check", err)
		}
	})

	t.Run("empty provider reference rejected", func(t *testing.T) {
		_, err := db.Pool.Exec(ctx,
			`INSERT INTO payments (id, merchant_id, amount, currency, order_id, status, provider_reference)
			 VALUES ($1, $2, 1, 'UAH', 'o', 'processing', '')`, uuid.Must(uuid.NewV7()), merchantID)
		if !postgres.IsCheckViolation(err, "payments_provider_reference_check") {
			t.Fatalf("err = %v, want payments_provider_reference_check", err)
		}
	})

	t.Run("second charge job for one payment rejected", func(t *testing.T) {
		paymentID, err := insertPayment(1, "USD", "o-jobs")
		if err != nil {
			t.Fatalf("insert payment: %v", err)
		}
		insertJob := func() error {
			_, err := db.Pool.Exec(ctx,
				`INSERT INTO jobs (id, kind, payment_id, status) VALUES ($1, 'charge', $2, 'pending')`,
				uuid.Must(uuid.NewV7()), paymentID)
			return err
		}
		if err := insertJob(); err != nil {
			t.Fatalf("first job: %v", err)
		}
		if err := insertJob(); !postgres.IsUniqueViolation(err, "jobs_payment_id_kind_key") {
			t.Fatalf("second job err = %v, want unique violation on jobs_payment_id_kind_key", err)
		}
	})

	t.Run("job kind and status checked", func(t *testing.T) {
		paymentID, err := insertPayment(1, "USD", "o-kinds")
		if err != nil {
			t.Fatalf("insert payment: %v", err)
		}
		_, err = db.Pool.Exec(ctx,
			`INSERT INTO jobs (id, kind, payment_id, status) VALUES ($1, 'refund', $2, 'pending')`,
			uuid.Must(uuid.NewV7()), paymentID)
		if !postgres.IsCheckViolation(err, "jobs_kind_check") {
			t.Fatalf("kind err = %v, want jobs_kind_check", err)
		}
		_, err = db.Pool.Exec(ctx,
			`INSERT INTO jobs (id, kind, payment_id, status) VALUES ($1, 'charge', $2, 'done')`,
			uuid.Must(uuid.NewV7()), paymentID)
		if !postgres.IsCheckViolation(err, "jobs_status_check") {
			t.Fatalf("status err = %v, want jobs_status_check", err)
		}
	})

	t.Run("migrations revert and re-apply cleanly", func(t *testing.T) {
		if err := MigrateReset(ctx, db.URL); err != nil {
			t.Fatalf("reset: %v", err)
		}
		var n int
		if err := db.Pool.QueryRow(ctx,
			`SELECT count(*) FROM information_schema.tables WHERE table_name IN ('merchants','payments','jobs')`).Scan(&n); err != nil {
			t.Fatalf("count tables: %v", err)
		}
		if n != 0 {
			t.Fatalf("%d feature tables left after reset, want 0", n)
		}
		if err := MigrateUp(ctx, db.URL); err != nil {
			t.Fatalf("re-apply: %v", err)
		}
	})
}
