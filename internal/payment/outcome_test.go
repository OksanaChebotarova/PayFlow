//go:build integration

package payment_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
)

func rowJSON(t *testing.T, db *testutil.Postgres, id uuid.UUID) string {
	t.Helper()
	var s string
	if err := db.Pool.QueryRow(context.Background(), `SELECT row_to_json(p)::text FROM payments p WHERE id = $1`, id).Scan(&s); err != nil {
		t.Fatalf("row json: %v", err)
	}
	return s
}

func statusAndRef(t *testing.T, db *testutil.Postgres, id uuid.UUID) (string, *string) {
	t.Helper()
	var st string
	var ref *string
	if err := db.Pool.QueryRow(context.Background(), `SELECT status, provider_reference FROM payments WHERE id = $1`, id).Scan(&st, &ref); err != nil {
		t.Fatal(err)
	}
	return st, ref
}

func TestApplyOutcome(t *testing.T) {
	db := testutil.NewPostgres(t)
	svc := newService(db)
	ctx := context.Background()

	t.Run("AC-16 declined and failed are applied", func(t *testing.T) {
		for _, outcome := range []payment.Status{payment.StatusDeclined, payment.StatusFailed, payment.StatusSucceeded} {
			id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
			if err := svc.ApplyOutcome(ctx, id, outcome); err != nil {
				t.Fatalf("ApplyOutcome(%s): %v", outcome, err)
			}
			got, err := svc.Get(ctx, testutil.MerchantA, id.String())
			if err != nil || got.Status != outcome {
				t.Fatalf("read after %s = %+v, %v", outcome, got, err)
			}
		}
	})

	t.Run("QG-1 (a) concurrent outcomes: exactly one applied, first wins", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		outcomes := []payment.Status{payment.StatusSucceeded, payment.StatusDeclined, payment.StatusFailed}
		const n = 10
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = svc.ApplyOutcome(ctx, id, outcomes[i%len(outcomes)])
			}()
		}
		wg.Wait()
		applied := -1
		for i, err := range errs {
			switch {
			case err == nil:
				if applied >= 0 {
					t.Fatalf("outcomes %d and %d both applied", applied, i)
				}
				applied = i
			case !errors.Is(err, payment.ErrAlreadyFinal):
				t.Fatalf("outcome %d err = %v", i, err)
			}
		}
		if applied < 0 {
			t.Fatal("no outcome applied")
		}
		if st, _ := statusAndRef(t, db, id); st != string(outcomes[applied%len(outcomes)]) {
			t.Fatalf("stored %s, applied %s", st, outcomes[applied%len(outcomes)])
		}
	})

	t.Run("QG-1 (c) / AC-12 outcome on a final payment leaves the row byte-identical", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{Status: "succeeded", ProviderReference: "ref-1"})
		before := rowJSON(t, db, id)
		for _, o := range []payment.Status{payment.StatusSucceeded, payment.StatusDeclined} {
			if err := svc.ApplyOutcome(ctx, id, o); !errors.Is(err, payment.ErrAlreadyFinal) {
				t.Fatalf("ApplyOutcome(%s) = %v, want ErrAlreadyFinal", o, err)
			}
		}
		if after := rowJSON(t, db, id); after != before {
			t.Fatalf("row changed:\n%s\n%s", before, after)
		}
	})

	t.Run("unknown payment id is not found and writes nothing", func(t *testing.T) {
		if err := svc.ApplyOutcome(ctx, uuid.Must(uuid.NewV7()), payment.StatusSucceeded); !errors.Is(err, payment.ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
	})

	t.Run("processing and unknown are not provider outcomes", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		before := rowJSON(t, db, id)
		for _, o := range []payment.Status{payment.StatusProcessing, payment.StatusUnknown, "bogus"} {
			if err := svc.ApplyOutcome(ctx, id, o); !errors.Is(err, payment.ErrInvalid) {
				t.Fatalf("ApplyOutcome(%q) = %v, want ErrInvalid", o, err)
			}
		}
		if rowJSON(t, db, id) != before {
			t.Fatal("row changed")
		}
	})
}

func TestRecordAcceptance(t *testing.T) {
	db := testutil.NewPostgres(t)
	var logs bytes.Buffer
	svc := payment.NewService(payment.NewRepository(db.Pool), slog.New(slog.NewJSONHandler(&logs, nil)))
	ctx := context.Background()

	t.Run("stores the reference once and never changes the status", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		res, err := svc.RecordAcceptance(ctx, id, "ref-a")
		if err != nil || res != payment.AcceptanceStored {
			t.Fatalf("first = %v, %v", res, err)
		}
		res, err = svc.RecordAcceptance(ctx, id, "ref-a")
		if err != nil || res != payment.AcceptanceAlreadyStored {
			t.Fatalf("repeat = %v, %v", res, err)
		}
		if st, ref := statusAndRef(t, db, id); st != "processing" || ref == nil || *ref != "ref-a" {
			t.Fatalf("row = %s %v", st, ref)
		}
	})

	t.Run("QG-1 (b) / AC-10 acceptance after succeeded keeps succeeded", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		if err := svc.ApplyOutcome(ctx, id, payment.StatusSucceeded); err != nil {
			t.Fatal(err)
		}
		if st, ref := statusAndRef(t, db, id); st != "succeeded" || ref != nil {
			t.Fatalf("the notification set the reference: %s %v", st, ref)
		}
		if res, err := svc.RecordAcceptance(ctx, id, "ref-b"); err != nil || res != payment.AcceptanceStored {
			t.Fatalf("record = %v, %v", res, err)
		}
		if st, ref := statusAndRef(t, db, id); st != "succeeded" || ref == nil || *ref != "ref-b" {
			t.Fatalf("row = %s %v", st, ref)
		}
	})

	t.Run("AC-14 a different reference never replaces the first; conflict logged", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{ProviderReference: "ref-first"})
		logs.Reset()
		res, err := svc.RecordAcceptance(ctx, id, "ref-other")
		if err != nil || res != payment.AcceptanceConflict {
			t.Fatalf("record = %v, %v", res, err)
		}
		if _, ref := statusAndRef(t, db, id); *ref != "ref-first" {
			t.Fatalf("reference replaced by %s", *ref)
		}
		var entry map[string]any
		line := strings.TrimSpace(logs.String())
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			t.Fatalf("log %q: %v", line, err)
		}
		if entry["msg"] != "provider reference conflict" || entry["payment_id"] != id.String() ||
			entry["stored_reference"] != "ref-first" || entry["received_reference"] != "ref-other" {
			t.Fatalf("conflict log = %v", entry)
		}
	})

	t.Run("AC-12b acceptance racing an outcome never changes the status", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); _, _ = svc.RecordAcceptance(ctx, id, "ref-race") }()
		go func() { defer wg.Done(); _ = svc.ApplyOutcome(ctx, id, payment.StatusDeclined) }()
		wg.Wait()
		if st, ref := statusAndRef(t, db, id); st != "declined" || ref == nil || *ref != "ref-race" {
			t.Fatalf("row = %s %v", st, ref)
		}
	})

	t.Run("unknown payment and empty reference", func(t *testing.T) {
		if _, err := svc.RecordAcceptance(ctx, uuid.Must(uuid.NewV7()), "r"); !errors.Is(err, payment.ErrNotFound) {
			t.Fatalf("unknown = %v", err)
		}
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		if _, err := svc.RecordAcceptance(ctx, id, ""); !errors.Is(err, payment.ErrInvalid) {
			t.Fatalf("empty reference = %v", err)
		}
	})
}
