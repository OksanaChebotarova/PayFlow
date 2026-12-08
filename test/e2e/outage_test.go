//go:build e2e

package e2e

import (
	"context"
	"testing"
	"time"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
)

// The compose worker's PAYFLOW_WORKER_RETRY_DELAY and PAYFLOW_PROVIDER_TIMEOUT
// defaults.
const (
	retryDelay      = 2 * time.Second
	providerTimeout = 2 * time.Second
)

// waitAttempts polls the mock until it saw at least n delivery attempts for
// id, asserting on every poll that the merchant still reads PROCESSING and
// never gets an error (AC-13: no failure caused by the outage).
func (s *scenario) waitAttempts(id string, n int, within time.Duration) mockRecord {
	s.t.Helper()
	deadline := time.Now().Add(within)
	for {
		if st := s.get(MerchantA, id).GetStatus(); st != payflowv1.PaymentStatus_PAYMENT_STATUS_PROCESSING {
			s.t.Fatalf("payment %s read %v during the outage; want PROCESSING", id, st)
		}
		rec := s.mockRecord(id)
		if len(rec.Attempts) >= n {
			return rec
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("mock saw %d attempts for %s within %v, want ≥ %d", len(rec.Attempts), id, within, n)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// TestProviderOutage: for each AC-13 failure shape the payment stays
// processing, the same charge request is redelivered after each fixed delay,
// and the payment succeeds once the provider is back, charged once.
func TestProviderOutage(t *testing.T) {
	for _, mode := range []string{"drop", "unavailable", "hang"} {
		t.Run(mode, func(t *testing.T) {
			s := newScenario(t)
			s.setMode(mode)
			created, _ := s.create(MerchantA, 2500, "USD", uniqueOrderID("outage-"+mode+"-"))
			id := created.GetPayment().GetId()

			s.waitAttempts(id, 3, 30*time.Second)
			s.setMode("notify")
			final, _ := s.waitFinal(MerchantA, id, 15*time.Second)
			if final.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_SUCCEEDED {
				t.Fatalf("after the outage: %v, want SUCCEEDED", final.GetStatus())
			}

			rec := s.mockRecord(id)
			if rec.ChargeCount != 1 {
				t.Fatalf("charge_count = %d, want 1", rec.ChargeCount)
			}
			failed := 0
			for i, a := range rec.Attempts {
				if a.Mode == mode {
					failed++
				}
				if i == 0 {
					continue
				}
				// The delay starts when the previous attempt ended: a hung
				// attempt lasts the provider timeout first.
				minGap := retryDelay
				if rec.Attempts[i-1].Mode == "hang" {
					minGap += providerTimeout
				}
				// Upper bound: the delay plus one worker poll and margin (test-plan
				// NFR "2.0 s to 3.0 s"); it catches a doubled or growing delay.
				maxGap := minGap + time.Second
				if gap := a.ArrivedAt.Sub(rec.Attempts[i-1].ArrivedAt); gap < minGap-clockSlack || gap > maxGap+clockSlack {
					t.Errorf("attempt %d arrived %v after the previous one; want %v to %v", i, gap, minGap, maxGap)
				}
			}
			if failed < 3 {
				t.Fatalf("%d attempts met mode %s, want ≥ 3", failed, mode)
			}
			if last := rec.Attempts[len(rec.Attempts)-1]; last.Mode != "notify" {
				t.Fatalf("last attempt met %s, want notify", last.Mode)
			}
		})
	}
}

// TestChargeOnceAfterLostAcceptance: the provider charges and its acceptance
// never arrives (hang); the redelivered charge request gets the original
// acceptance, nothing is charged twice, and PayFlow stores that one reference
// (AC-14).
func TestChargeOnceAfterLostAcceptance(t *testing.T) {
	s := newScenario(t)
	s.setMode("hang")
	created, _ := s.create(MerchantA, 700, "EUR", uniqueOrderID("charge-once-"))
	id := created.GetPayment().GetId()

	s.waitAttempts(id, 1, 10*time.Second)
	s.setMode("notify")
	if final, _ := s.waitFinal(MerchantA, id, 15*time.Second); final.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_SUCCEEDED {
		t.Fatalf("final = %v", final.GetStatus())
	}

	rec := s.mockRecord(id)
	if rec.ChargeCount != 1 || rec.ProviderReference == nil {
		t.Fatalf("mock record = %+v, want charged once with a reference", rec)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		var stored *string
		if err := stack.pool.QueryRow(context.Background(),
			`SELECT provider_reference FROM payments WHERE id = $1`, id).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored != nil {
			if *stored != *rec.ProviderReference {
				t.Fatalf("stored reference %q, mock's %q", *stored, *rec.ProviderReference)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("acceptance never recorded")
		}
		time.Sleep(100 * time.Millisecond)
	}
}
