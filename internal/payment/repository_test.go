//go:build integration

package payment_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
)

func newService(db *testutil.Postgres) *payment.Service {
	return payment.NewService(payment.NewRepository(db.Pool), slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func count(t *testing.T, db *testutil.Postgres, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count %q: %v", sql, err)
	}
	return n
}

func TestCreateAndGet(t *testing.T) {
	db := testutil.NewPostgres(t)
	svc := newService(db)
	ctx := context.Background()

	t.Run("AC-01 create records processing payment and exactly one pending charge job", func(t *testing.T) {
		orderID := strings.Repeat("я", 64)
		p, err := svc.Create(ctx, testutil.MerchantA, payment.Input{Amount: 1000, Currency: "UAH", OrderID: orderID})
		if err != nil {
			t.Fatalf("Create: %v", err)
		}
		if p.Status != payment.StatusProcessing || p.ID.Version() != 7 || p.CreatedAt.IsZero() {
			t.Fatalf("created = %+v", p)
		}
		if n := count(t, db, `SELECT count(*) FROM payments WHERE id = $1 AND merchant_id = $2 AND status = 'processing'`, p.ID, testutil.MerchantA); n != 1 {
			t.Fatalf("payment rows = %d", n)
		}
		if n := count(t, db, `SELECT count(*) FROM jobs WHERE payment_id = $1`, p.ID); n != 1 {
			t.Fatalf("jobs for payment = %d, want 1", n)
		}
		if n := count(t, db, `SELECT count(*) FROM jobs WHERE payment_id = $1 AND kind = 'charge' AND status = 'pending' AND attempts = 0 AND next_attempt_at <= now()`, p.ID); n != 1 {
			t.Fatal("charge job not pending and due")
		}

		got, err := svc.Get(ctx, testutil.MerchantA, p.ID.String())
		if err != nil {
			t.Fatalf("Get: %v", err)
		}
		if got.OrderID != orderID || got.Amount != 1000 || got.Currency != "UAH" || got.Status != payment.StatusProcessing || got.MerchantID != testutil.MerchantA {
			t.Fatalf("AC-07 read = %+v", got)
		}
	})

	t.Run("AC-06 foreign payment answers exactly like a missing one", func(t *testing.T) {
		foreign := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{MerchantID: testutil.MerchantB})
		_, errForeign := svc.Get(ctx, testutil.MerchantA, foreign.String())
		_, errMissing := svc.Get(ctx, testutil.MerchantA, uuid.Must(uuid.NewV7()).String())
		if !errors.Is(errForeign, payment.ErrNotFound) || !errors.Is(errMissing, payment.ErrNotFound) {
			t.Fatalf("errors = %v / %v, want ErrNotFound", errForeign, errMissing)
		}
		if errForeign.Error() != errMissing.Error() {
			t.Fatalf("foreign %q differs from missing %q", errForeign, errMissing)
		}
		if _, err := svc.Get(ctx, testutil.MerchantB, foreign.String()); err != nil {
			t.Fatalf("owner read: %v", err)
		}
	})

	t.Run("AC-08 malformed id is not found", func(t *testing.T) {
		if _, err := svc.Get(ctx, testutil.MerchantA, "not-a-uuid"); !errors.Is(err, payment.ErrNotFound) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("AC-07 final status is read back", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{Status: "declined"})
		got, err := svc.Get(ctx, testutil.MerchantA, id.String())
		if err != nil || got.Status != payment.StatusDeclined {
			t.Fatalf("Get = %+v, %v", got, err)
		}
	})

	t.Run("invalid input inserts nothing", func(t *testing.T) {
		before := count(t, db, `SELECT count(*) FROM payments`)
		_, err := svc.Create(ctx, testutil.MerchantA, payment.Input{Amount: -1, Currency: "uah", OrderID: " "})
		if !errors.Is(err, payment.ErrInvalid) {
			t.Fatalf("err = %v", err)
		}
		if after := count(t, db, `SELECT count(*) FROM payments`); after != before {
			t.Fatalf("payments %d → %d", before, after)
		}
	})
}

func TestCreateWithoutChargeJobCreatesNothing(t *testing.T) {
	db := testutil.NewPostgres(t)
	svc := newService(db)
	ctx := context.Background()

	// Make every new jobs row fail, so the second statement of the create
	// transaction breaks after the payment row was inserted (AC-15).
	if _, err := db.Pool.Exec(ctx, `ALTER TABLE jobs ADD CONSTRAINT test_block_jobs CHECK (false) NOT VALID`); err != nil {
		t.Fatal(err)
	}
	before := count(t, db, `SELECT count(*) FROM payments`)
	_, err := svc.Create(ctx, testutil.MerchantA, payment.Input{Amount: 1, Currency: "EUR", OrderID: "o-15"})
	if !errors.Is(err, payment.ErrTryAgain) {
		t.Fatalf("err = %v, want ErrTryAgain", err)
	}
	if after := count(t, db, `SELECT count(*) FROM payments`); after != before {
		t.Fatalf("payments %d → %d: a payment exists without its charge job", before, after)
	}
}

// Review R4: input that slipped past Go validation but that PostgreSQL
// refuses (a CHECK on payments, or a data exception such as a NUL byte) is
// ErrStoreRejected, not "try again": a retry would be refused the same way.
func TestRepositoryCreateRejectedInputIsNotTryAgain(t *testing.T) {
	db := testutil.NewPostgres(t)
	repo := payment.NewRepository(db.Pool)
	ctx := context.Background()
	for name, orderID := range map[string]string{
		"NUL byte":      "a\x00b",
		"over 64 runes": strings.Repeat("x", 65),
	} {
		t.Run(name, func(t *testing.T) {
			id, _ := uuid.NewV7()
			jobID, _ := uuid.NewV7()
			_, err := repo.Create(ctx, payment.Payment{
				ID: id, MerchantID: testutil.MerchantA, Amount: 1, Currency: "UAH", OrderID: orderID, Status: payment.StatusProcessing,
			}, jobID)
			if !errors.Is(err, payment.ErrStoreRejected) {
				t.Fatalf("err = %v, want ErrStoreRejected", err)
			}
		})
	}
}
