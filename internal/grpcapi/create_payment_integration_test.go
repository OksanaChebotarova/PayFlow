//go:build integration

package grpcapi

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
	"github.com/OksanaChebotarova/PayFlow/internal/merchant"
	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
)

func newDBClient(t *testing.T, db *testutil.Postgres) payflowv1.PaymentServiceClient {
	t.Helper()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	return newTestClient(t, Deps{
		Merchants: merchant.NewRepository(db.Pool),
		Payments:  payment.NewService(payment.NewRepository(db.Pool), logger),
	})
}

func countRows(t *testing.T, db *testutil.Postgres, table string) int {
	t.Helper()
	var n int
	if err := db.Pool.QueryRow(context.Background(), `SELECT count(*) FROM `+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func TestCreatePaymentOverDB(t *testing.T) {
	db := testutil.NewPostgres(t)
	c := newDBClient(t, db)

	orderID := "  " + strings.Repeat("я", 60) + "  "
	resp, err := c.CreatePayment(asMerchant(testutil.MerchantA), &payflowv1.CreatePaymentRequest{Amount: 1000, Currency: "UAH", OrderId: orderID})
	if err != nil {
		t.Fatalf("CreatePayment: %v", err)
	}
	p := resp.GetPayment()
	if p.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_PROCESSING || p.GetOrderId() != orderID {
		t.Fatalf("payment = %v", p)
	}
	var stored string
	var jobs int
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT p.order_id, (SELECT count(*) FROM jobs j WHERE j.payment_id = p.id AND j.status = 'pending')
		 FROM payments p WHERE p.id = $1 AND p.merchant_id = $2`, p.GetId(), testutil.MerchantA).Scan(&stored, &jobs); err != nil {
		t.Fatalf("read back: %v", err)
	}
	if stored != orderID || jobs != 1 {
		t.Fatalf("stored order id %q, pending jobs %d", stored, jobs)
	}

	before := countRows(t, db, "payments")
	if _, err := c.CreatePayment(asMerchant(testutil.MerchantA), &payflowv1.CreatePaymentRequest{Amount: 0, Currency: "uah"}); err == nil {
		t.Fatal("invalid create accepted")
	}
	if _, err := c.CreatePayment(context.Background(), &payflowv1.CreatePaymentRequest{Amount: 1, Currency: "UAH", OrderId: "o"}); err == nil {
		t.Fatal("unidentified create accepted")
	}
	if after := countRows(t, db, "payments"); after != before {
		t.Fatalf("payments %d → %d after refused creates", before, after)
	}
}
