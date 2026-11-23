package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/provider"
)

// fakeTx implements only what the worker calls on a transaction.
type fakeTx struct {
	pgx.Tx
	committed, rolledBack bool
}

func (t *fakeTx) Commit(context.Context) error   { t.committed = true; return nil }
func (t *fakeTx) Rollback(context.Context) error { t.rolledBack = !t.committed; return nil }

type fakeQueue struct {
	job         Job
	due         bool
	tx          *fakeTx
	rescheduled []time.Duration
	closedAs    []JobStatus
	claimErr    error
}

func (q *fakeQueue) Begin(context.Context) (pgx.Tx, error) { q.tx = &fakeTx{}; return q.tx, nil }
func (q *fakeQueue) ClaimDue(context.Context, pgx.Tx) (Job, bool, error) {
	return q.job, q.due, q.claimErr
}
func (q *fakeQueue) Reschedule(_ context.Context, _ pgx.Tx, id uuid.UUID, d time.Duration) error {
	if id != q.job.ID {
		panic("reschedule of another job")
	}
	q.rescheduled = append(q.rescheduled, d)
	return nil
}
func (q *fakeQueue) Close(_ context.Context, _ pgx.Tx, id uuid.UUID, s JobStatus) error {
	if id != q.job.ID {
		panic("close of another job")
	}
	q.closedAs = append(q.closedAs, s)
	return nil
}

type fakeCharger struct {
	attempt provider.Attempt
	err     error
	reqs    []provider.ChargeRequest
}

func (c *fakeCharger) Charge(_ context.Context, req provider.ChargeRequest) (provider.Attempt, error) {
	c.reqs = append(c.reqs, req)
	return c.attempt, c.err
}

type fakeRecorder struct {
	result payment.AcceptanceResult
	err    error
	refs   []string
}

func (r *fakeRecorder) RecordAcceptance(_ context.Context, _ uuid.UUID, ref string) (payment.AcceptanceResult, error) {
	r.refs = append(r.refs, ref)
	return r.result, r.err
}

func newJob(status payment.Status, attempts int) Job {
	return Job{ID: uuid.New(), PaymentID: uuid.New(), Amount: 1000, Currency: "UAH", Attempts: attempts, PaymentStatus: status}
}

func newTestWorker(q *fakeQueue, c *fakeCharger, r *fakeRecorder) (*Worker, *bytes.Buffer) {
	var logs bytes.Buffer
	return New(q, c, r, slog.New(slog.NewJSONHandler(&logs, nil)), Config{PollInterval: 10 * time.Millisecond, RetryDelay: 2 * time.Second}), &logs
}

func entries(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func findLog(t *testing.T, buf *bytes.Buffer, msg string) map[string]any {
	t.Helper()
	for _, e := range entries(t, buf) {
		if e["msg"] == msg {
			return e
		}
	}
	t.Fatalf("no %q log entry in %s", msg, buf.String())
	return nil
}

func TestRunOnceNothingDue(t *testing.T) {
	q := &fakeQueue{}
	c := &fakeCharger{}
	w, _ := newTestWorker(q, c, &fakeRecorder{})
	processed, err := w.RunOnce(context.Background())
	if err != nil || processed {
		t.Fatalf("RunOnce = %v, %v; want nothing processed", processed, err)
	}
	if len(c.reqs) != 0 || q.tx.committed {
		t.Fatal("charged or committed with no job due")
	}
}

func TestRunOnceFinalPaymentIsSkipped(t *testing.T) {
	for _, st := range []payment.Status{payment.StatusSucceeded, payment.StatusDeclined, payment.StatusFailed} {
		t.Run(string(st), func(t *testing.T) {
			q := &fakeQueue{job: newJob(st, 1), due: true}
			c := &fakeCharger{}
			w, logs := newTestWorker(q, c, &fakeRecorder{})
			if processed, err := w.RunOnce(context.Background()); err != nil || !processed {
				t.Fatalf("RunOnce = %v, %v", processed, err)
			}
			if len(c.reqs) != 0 {
				t.Fatal("charge request delivered for a final payment (AC-18)")
			}
			if len(q.closedAs) != 1 || q.closedAs[0] != JobSkipped || !q.tx.committed {
				t.Fatalf("closed %v committed %v", q.closedAs, q.tx.committed)
			}
			e := findLog(t, logs, "charge job skipped")
			if e["reason"] != "payment_final" || e["payment_id"] != q.job.PaymentID.String() || e["job_id"] != q.job.ID.String() || e["payment_status"] != string(st) {
				t.Fatalf("skip log = %v", e)
			}
		})
	}
}

func TestRunOnceRetryableReschedulesSameJob(t *testing.T) {
	q := &fakeQueue{job: newJob(payment.StatusProcessing, 2), due: true}
	c := &fakeCharger{attempt: provider.Attempt{Class: provider.Retryable, StatusCode: 503, Reason: "provider answered 503"}}
	rec := &fakeRecorder{}
	w, logs := newTestWorker(q, c, rec)
	if _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(c.reqs) != 1 || c.reqs[0] != (provider.ChargeRequest{PaymentID: q.job.PaymentID, Amount: 1000, Currency: "UAH"}) {
		t.Fatalf("charge requests = %+v", c.reqs)
	}
	if len(q.rescheduled) != 1 || q.rescheduled[0] != 2*time.Second || len(q.closedAs) != 0 || !q.tx.committed {
		t.Fatalf("rescheduled %v closed %v committed %v", q.rescheduled, q.closedAs, q.tx.committed)
	}
	if len(rec.refs) != 0 {
		t.Fatal("acceptance recorded for a retryable attempt")
	}
	e := findLog(t, logs, "charge attempt")
	if e["class"] != "retryable" || e["attempt"] != float64(3) || e["job_id"] != q.job.ID.String() ||
		e["payment_id"] != q.job.PaymentID.String() || e["amount"] != float64(1000) || e["currency"] != "UAH" {
		t.Fatalf("attempt log = %v", e)
	}
}

func TestRunOnceRefusedClosesJob(t *testing.T) {
	q := &fakeQueue{job: newJob(payment.StatusProcessing, 0), due: true}
	c := &fakeCharger{attempt: provider.Attempt{Class: provider.Refused, StatusCode: 400, Reason: "refused"}}
	w, logs := newTestWorker(q, c, &fakeRecorder{})
	if _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(q.closedAs) != 1 || q.closedAs[0] != JobRefused || len(q.rescheduled) != 0 || !q.tx.committed {
		t.Fatalf("closed %v rescheduled %v", q.closedAs, q.rescheduled)
	}
	if e := findLog(t, logs, "charge attempt"); e["class"] != "refused" || e["http_status"] != float64(400) {
		t.Fatalf("attempt log = %v", e)
	}
}

func TestRunOnceAcceptedRecordsThenCloses(t *testing.T) {
	for _, res := range []payment.AcceptanceResult{payment.AcceptanceStored, payment.AcceptanceAlreadyStored, payment.AcceptanceConflict} {
		t.Run(res.String(), func(t *testing.T) {
			q := &fakeQueue{job: newJob(payment.StatusProcessing, 0), due: true}
			c := &fakeCharger{attempt: provider.Attempt{Class: provider.Accepted, StatusCode: 200, ProviderReference: "ref-1"}}
			rec := &fakeRecorder{result: res}
			w, logs := newTestWorker(q, c, rec)
			if _, err := w.RunOnce(context.Background()); err != nil {
				t.Fatal(err)
			}
			if len(rec.refs) != 1 || rec.refs[0] != "ref-1" {
				t.Fatalf("recorded %v", rec.refs)
			}
			if len(q.closedAs) != 1 || q.closedAs[0] != JobDelivered || !q.tx.committed {
				t.Fatalf("closed %v committed %v", q.closedAs, q.tx.committed)
			}
			if e := findLog(t, logs, "charge attempt"); e["class"] != "accepted" || e["provider_reference"] != "ref-1" {
				t.Fatalf("attempt log = %v", e)
			}
		})
	}
}

func TestRunOnceRecordFailureLeavesJobDue(t *testing.T) {
	q := &fakeQueue{job: newJob(payment.StatusProcessing, 0), due: true}
	c := &fakeCharger{attempt: provider.Attempt{Class: provider.Accepted, ProviderReference: "ref-1"}}
	w, _ := newTestWorker(q, c, &fakeRecorder{err: errors.New("db down")})
	if _, err := w.RunOnce(context.Background()); err == nil {
		t.Fatal("RunOnce hid the record failure")
	}
	if q.tx.committed || !q.tx.rolledBack || len(q.closedAs) != 0 {
		t.Fatalf("committed %v rolled back %v closed %v; want rolled back so the job is due again", q.tx.committed, q.tx.rolledBack, q.closedAs)
	}
}

func TestRunOnceCancelledMidCallRollsBack(t *testing.T) {
	q := &fakeQueue{job: newJob(payment.StatusProcessing, 0), due: true}
	c := &fakeCharger{err: context.Canceled}
	w, _ := newTestWorker(q, c, &fakeRecorder{})
	if _, err := w.RunOnce(context.Background()); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
	if q.tx.committed || !q.tx.rolledBack || len(q.rescheduled)+len(q.closedAs) != 0 {
		t.Fatal("cancelled attempt was recorded")
	}
}

func TestRunStopsOnContextCancel(t *testing.T) {
	q := &fakeQueue{}
	w, _ := newTestWorker(q, &fakeCharger{}, &fakeRecorder{})
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	time.Sleep(50 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Run did not stop after cancel")
	}
}
