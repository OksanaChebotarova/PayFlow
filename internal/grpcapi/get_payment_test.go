//go:build integration

package grpcapi

import (
	"bytes"
	"context"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
)

func TestGetPaymentOverDB(t *testing.T) {
	db := testutil.NewPostgres(t)
	c := newDBClient(t, db)
	ctx := asMerchant(testutil.MerchantA)

	t.Run("AC-07 own payment: status, amount, currency, order id", func(t *testing.T) {
		created, err := c.CreatePayment(ctx, &payflowv1.CreatePaymentRequest{Amount: 4200, Currency: "EUR", OrderId: "ord-7"})
		if err != nil {
			t.Fatal(err)
		}
		got, err := c.GetPayment(ctx, &payflowv1.GetPaymentRequest{PaymentId: created.GetPayment().GetId()})
		if err != nil {
			t.Fatalf("GetPayment: %v", err)
		}
		if !proto.Equal(got.GetPayment(), created.GetPayment()) {
			t.Fatalf("read %v, created %v", got.GetPayment(), created.GetPayment())
		}

		declined := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{Status: "declined", Amount: 5, Currency: "USD", OrderID: "o-d"})
		got, err = c.GetPayment(ctx, &payflowv1.GetPaymentRequest{PaymentId: declined.String()})
		if err != nil {
			t.Fatal(err)
		}
		p := got.GetPayment()
		if p.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_DECLINED || p.GetAmount() != 5 || p.GetCurrency() != "USD" || p.GetOrderId() != "o-d" {
			t.Fatalf("declined read = %v", p)
		}
	})

	t.Run("QG-5 malformed, unknown and foreign ids answer byte-identically", func(t *testing.T) {
		foreign := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{MerchantID: testutil.MerchantB})
		ids := map[string]string{
			"malformed": "x",
			"empty":     "",
			"unknown":   uuid.Must(uuid.NewV7()).String(),
			"foreign":   foreign.String(),
		}
		var first []byte
		for name, id := range ids {
			_, err := c.GetPayment(ctx, &payflowv1.GetPaymentRequest{PaymentId: id})
			st := status.Convert(err)
			if st.Code() != codes.NotFound || errorInfoReason(t, st) != "PAYMENT_NOT_FOUND" {
				t.Fatalf("%s: status = %v / %q", name, st.Code(), errorInfoReason(t, st))
			}
			raw, merr := proto.MarshalOptions{Deterministic: true}.Marshal(st.Proto())
			if merr != nil {
				t.Fatal(merr)
			}
			if first == nil {
				first = raw
			} else if !bytes.Equal(first, raw) {
				t.Fatalf("%s: status bytes differ", name)
			}
		}
	})

	t.Run("AC-05 unidentified read reveals nothing", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		for _, c2 := range []context.Context{context.Background(), asMerchant(uuid.New())} {
			_, err := c.GetPayment(c2, &payflowv1.GetPaymentRequest{PaymentId: id.String()})
			st := status.Convert(err)
			if st.Code() != codes.Unauthenticated || errorInfoReason(t, st) != "MERCHANT_UNKNOWN" {
				t.Fatalf("status = %v", st)
			}
		}
	})
}
