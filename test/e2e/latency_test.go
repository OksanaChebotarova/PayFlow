//go:build e2e

package e2e

import (
	"os"
	"slices"
	"testing"
	"time"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
)

func p95(ds []time.Duration) time.Duration {
	sorted := slices.Clone(ds)
	slices.Sort(sorted)
	return sorted[(len(sorted)*95+99)/100-1]
}

// TestLatency checks the spec §6 NFRs on the local stack: create
// acknowledged p95 ≤ 200 ms and read by id p95 ≤ 100 ms over 100 sequential
// calls each, after a short warm-up.
// It runs only with PAYFLOW_E2E_LATENCY=1 (make test-e2e-latency): shared CI
// runners make latency numbers noisy, so CI runs it on a schedule, not per
// pull request (test-plan §CI placement, SAD R6).
func TestLatency(t *testing.T) {
	if os.Getenv("PAYFLOW_E2E_LATENCY") != "1" {
		t.Skip("latency scenario: set PAYFLOW_E2E_LATENCY=1 (make test-e2e-latency)")
	}
	s := newScenario(t)
	for range 10 { // warm-up: connections, plans, caches
		created, _ := s.create(MerchantA, 100, "UAH", uniqueOrderID("latency-warmup-"))
		s.get(MerchantA, created.GetPayment().GetId())
	}

	const n = 100
	creates := make([]time.Duration, 0, n)
	ids := make([]string, 0, n)
	for range n {
		start := time.Now()
		created, ack := s.create(MerchantA, 100, "UAH", uniqueOrderID("latency-"))
		creates = append(creates, ack.Sub(start))
		ids = append(ids, created.GetPayment().GetId())
	}
	reads := make([]time.Duration, 0, n)
	for _, id := range ids {
		start := time.Now()
		s.get(MerchantA, id)
		reads = append(reads, time.Since(start))
	}

	pc, pr := p95(creates), p95(reads)
	t.Logf("create p95 %v, read p95 %v", pc, pr)
	if pc > 200*time.Millisecond {
		t.Errorf("create p95 = %v, budget 200ms", pc)
	}
	if pr > 100*time.Millisecond {
		t.Errorf("read p95 = %v, budget 100ms", pr)
	}

	// Let the burst settle so the suite's KPI check sees no payment left behind.
	if p, _ := s.waitFinal(MerchantA, ids[len(ids)-1], 30*time.Second); p.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_SUCCEEDED {
		t.Fatalf("last latency payment = %v", p.GetStatus())
	}
}
