//go:build e2e

package e2e

import (
	"testing"
	"time"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
)

// TestWalkingPath: create → the worker delivers → the mock notifies →
// succeeded, within the NFR budgets (QG-3, AC-01, AC-07, AC-09).
func TestWalkingPath(t *testing.T) {
	s := newScenario(t)

	created, ack := s.create(MerchantA, 1000, "UAH", uniqueOrderID("walk-"))
	p := created.GetPayment()
	if p.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_PROCESSING || p.GetAmount() != 1000 || p.GetCurrency() != "UAH" {
		t.Fatalf("AC-01 create answer = %v", p)
	}

	final, succeededAt := s.waitFinal(MerchantA, p.GetId(), 5*time.Second)
	if final.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_SUCCEEDED {
		t.Fatalf("final status = %v", final.GetStatus())
	}
	if final.GetAmount() != 1000 || final.GetCurrency() != "UAH" || final.GetOrderId() != p.GetOrderId() || final.GetId() != p.GetId() {
		t.Fatalf("AC-07 read = %v, created %v", final, p)
	}
	if d := succeededAt.Sub(ack); d > 5*time.Second {
		t.Fatalf("AC-09 create → succeeded took %v, budget 5s", d)
	}

	rec := s.mockRecord(p.GetId())
	if rec.ChargeCount != 1 {
		t.Fatalf("mock charge_count = %d, want 1", rec.ChargeCount)
	}
	if len(rec.Attempts) == 0 {
		t.Fatal("mock saw no delivery attempt")
	}
	if d := rec.Attempts[0].ArrivedAt.Sub(ack); d > time.Second+clockSlack {
		t.Fatalf("first delivery attempt %v after create ack, budget 1s", d)
	}
	if rec.NotificationSentAt == nil {
		t.Fatal("mock never sent the success notification")
	}
	if d := rec.NotificationSentAt.Sub(rec.Attempts[0].ArrivedAt); d > time.Second {
		t.Fatalf("notification sent %v after acceptance, budget 1s", d)
	}
	t.Logf("timings: ack→first attempt %v, attempt→notification %v, ack→succeeded read %v",
		rec.Attempts[0].ArrivedAt.Sub(ack), rec.NotificationSentAt.Sub(rec.Attempts[0].ArrivedAt), succeededAt.Sub(ack))
}
