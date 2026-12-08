//go:build integration

package worker_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/provider"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
	"github.com/OksanaChebotarova/PayFlow/internal/worker"
)

// fakeProvider answers per a scripted list of status codes, then 200.
type fakeProvider struct {
	mu       sync.Mutex
	script   []int
	requests atomic.Int32
	ids      []string
	nulRefID string // payment id whose acceptance carries a NUL in the reference
}

func (f *fakeProvider) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.requests.Add(1)
	var body struct {
		PaymentID string `json:"payment_id"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.mu.Lock()
	f.ids = append(f.ids, body.PaymentID)
	code := http.StatusOK
	if len(f.script) > 0 {
		code, f.script = f.script[0], f.script[1:]
	}
	nulRef := body.PaymentID != "" && body.PaymentID == f.nulRefID
	f.mu.Unlock()
	if code != http.StatusOK {
		w.WriteHeader(code)
		return
	}
	ref := "ref-" + body.PaymentID
	if nulRef {
		ref = `ref\u0000` + body.PaymentID // valid JSON, rejected by PostgreSQL text (22021)
	}
	_, _ = w.Write([]byte(`{"payment_id":"` + body.PaymentID + `","provider_reference":"` + ref + `"}`))
}

func setup(t *testing.T, script ...int) (*testutil.Postgres, *worker.Worker, *fakeProvider, *payment.Service) {
	t.Helper()
	db := testutil.NewPostgres(t)
	fp := &fakeProvider{script: script}
	srv := httptest.NewServer(fp)
	t.Cleanup(srv.Close)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	payments := payment.NewService(payment.NewRepository(db.Pool), logger)
	w := worker.New(worker.NewRepository(db.Pool), provider.NewClient(srv.URL, time.Second, nil), payments, logger,
		worker.Config{PollInterval: 10 * time.Millisecond, RetryDelay: 100 * time.Millisecond})
	return db, w, fp, payments
}

func jobState(t *testing.T, db *testutil.Postgres, paymentID any) (string, int, int) {
	t.Helper()
	var status string
	var attempts, jobs int
	if err := db.Pool.QueryRow(context.Background(),
		`SELECT min(status), max(attempts), count(*) FROM jobs WHERE payment_id = $1`, paymentID).Scan(&status, &attempts, &jobs); err != nil {
		t.Fatal(err)
	}
	return status, attempts, jobs
}

func runUntil(t *testing.T, w *worker.Worker, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not reached within 5s")
		}
		if _, err := w.RunOnce(context.Background()); err != nil {
			t.Fatalf("RunOnce: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestWorkerQG1dFinalPaymentNeverDelivered(t *testing.T) {
	db, w, fp, _ := setup(t)
	p := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{Status: "succeeded"})
	testutil.InsertChargeJob(t, db.Pool, p, testutil.JobFixture{})
	if processed, err := w.RunOnce(context.Background()); err != nil || !processed {
		t.Fatalf("RunOnce = %v, %v", processed, err)
	}
	if status, attempts, _ := jobState(t, db, p); status != "skipped" || attempts != 0 {
		t.Fatalf("job = %s/%d, want skipped/0", status, attempts)
	}
	if n := fp.requests.Load(); n != 0 {
		t.Fatalf("provider saw %d requests, want 0", n)
	}
}

func TestWorkerRetriesSameJobThenAccepts(t *testing.T) {
	db, w, fp, payments := setup(t, 503, 503, 500)
	created, err := payments.Create(context.Background(), testutil.MerchantA, payment.Input{Amount: 10, Currency: "USD", OrderID: "o"})
	if err != nil {
		t.Fatal(err)
	}
	runUntil(t, w, func() bool { s, _, _ := jobState(t, db, created.ID); return s == "delivered" })

	status, attempts, jobs := jobState(t, db, created.ID)
	if status != "delivered" || attempts != 4 || jobs != 1 {
		t.Fatalf("job = %s attempts %d jobs %d, want delivered/4/1", status, attempts, jobs)
	}
	got, err := payments.Get(context.Background(), testutil.MerchantA, created.ID.String())
	if err != nil || got.Status != payment.StatusProcessing || got.ProviderReference != "ref-"+created.ID.String() {
		t.Fatalf("payment = %+v, %v; want processing with the reference", got, err)
	}
	for i, id := range fp.ids {
		if id != created.ID.String() {
			t.Fatalf("request %d carried payment id %s", i, id)
		}
	}
}

func TestWorkerRefusedClosesAndLeavesProcessing(t *testing.T) {
	db, w, _, payments := setup(t, 400)
	created, err := payments.Create(context.Background(), testutil.MerchantA, payment.Input{Amount: 10, Currency: "USD", OrderID: "o"})
	if err != nil {
		t.Fatal(err)
	}
	runUntil(t, w, func() bool { s, _, _ := jobState(t, db, created.ID); return s != "pending" })
	if status, attempts, _ := jobState(t, db, created.ID); status != "refused" || attempts != 1 {
		t.Fatalf("job = %s/%d", status, attempts)
	}
	if got, _ := payments.Get(context.Background(), testutil.MerchantA, created.ID.String()); got.Status != payment.StatusProcessing {
		t.Fatalf("payment status = %s", got.Status)
	}
}

// Review R3: a job whose acceptance can never be recorded is pushed back by
// the retry delay, so a younger job behind it is still delivered.
func TestWorkerFailingJobDoesNotBlockTheQueue(t *testing.T) {
	db, w, fp, payments := setup(t)
	stuck, err := payments.Create(context.Background(), testutil.MerchantA, payment.Input{Amount: 10, Currency: "UAH", OrderID: "stuck"})
	if err != nil {
		t.Fatal(err)
	}
	fp.mu.Lock()
	fp.nulRefID = stuck.ID.String()
	fp.mu.Unlock()
	behind, err := payments.Create(context.Background(), testutil.MerchantA, payment.Input{Amount: 10, Currency: "UAH", OrderID: "behind"})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = w.Run(ctx) }()

	deadline := time.Now().Add(3 * time.Second)
	for {
		if s, _, _ := jobState(t, db, behind.ID); s == "delivered" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the job behind a failing one was not delivered within 3s")
		}
		time.Sleep(10 * time.Millisecond)
	}
	cancel()
	status, attempts, _ := jobState(t, db, stuck.ID)
	if status != "pending" || attempts < 1 {
		t.Fatalf("failing job = %s/%d; want pending with its failed attempts counted", status, attempts)
	}
}

func TestWorkerRunDeliversWithinOneSecond(t *testing.T) {
	db, w, _, payments := setup(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() { _ = w.Run(ctx) }()

	start := time.Now()
	created, err := payments.Create(context.Background(), testutil.MerchantA, payment.Input{Amount: 10, Currency: "UAH", OrderID: "o"})
	if err != nil {
		t.Fatal(err)
	}
	for {
		if s, _, _ := jobState(t, db, created.ID); s == "delivered" {
			break
		}
		if time.Since(start) > time.Second {
			t.Fatal("charge request not delivered within 1s of create")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
