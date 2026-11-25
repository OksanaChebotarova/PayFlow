package payment

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// fakeStore records calls; every method fails the test unless configured.
type fakeStore struct {
	t         *testing.T
	createErr error
	created   []Payment
	jobIDs    []uuid.UUID
	getCalls  int
	get       func(id, merchantID uuid.UUID) (Payment, error)
}

func (f *fakeStore) Create(_ context.Context, p Payment, jobID uuid.UUID) (Payment, error) {
	if f.createErr != nil {
		return Payment{}, f.createErr
	}
	f.created = append(f.created, p)
	f.jobIDs = append(f.jobIDs, jobID)
	return p, nil
}

func (f *fakeStore) Get(_ context.Context, id, merchantID uuid.UUID) (Payment, error) {
	f.getCalls++
	if f.get == nil {
		f.t.Fatal("unexpected store Get")
	}
	return f.get(id, merchantID)
}

func (f *fakeStore) ApplyOutcome(context.Context, uuid.UUID, Status) (Status, bool, error) {
	f.t.Fatal("unexpected store ApplyOutcome")
	return "", false, nil
}

func (f *fakeStore) SetProviderReference(context.Context, uuid.UUID, string) (string, bool, error) {
	f.t.Fatal("unexpected store SetProviderReference")
	return "", false, nil
}

func TestServiceApplyOutcomeRejectsNonOutcomesWithoutStore(t *testing.T) {
	svc, _ := newTestService(t, &fakeStore{t: t})
	for _, s := range []Status{StatusProcessing, StatusUnknown, ""} {
		if err := svc.ApplyOutcome(context.Background(), uuid.New(), s); !errors.Is(err, ErrInvalid) {
			t.Errorf("ApplyOutcome(%q) = %v, want ErrInvalid", s, err)
		}
	}
}

func newTestService(t *testing.T, st *fakeStore) (*Service, *bytes.Buffer) {
	t.Helper()
	var buf bytes.Buffer
	return NewService(st, slog.New(slog.NewJSONHandler(&buf, nil))), &buf
}

func TestServiceCreateValid(t *testing.T) {
	st := &fakeStore{t: t}
	svc, logs := newTestService(t, st)
	merchant := uuid.Must(uuid.NewV7())

	p, err := svc.Create(context.Background(), merchant, Input{Amount: 1000, Currency: "UAH", OrderID: "  ord  "})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if len(st.created) != 1 {
		t.Fatalf("store Create calls = %d, want 1", len(st.created))
	}
	got := st.created[0]
	if got.ID.Version() != 7 || st.jobIDs[0].Version() != 7 || got.ID == st.jobIDs[0] {
		t.Fatalf("ids payment=%s job=%s, want distinct UUIDv7", got.ID, st.jobIDs[0])
	}
	if got.MerchantID != merchant || got.Amount != 1000 || got.Currency != "UAH" || got.OrderID != "  ord  " || got.Status != StatusProcessing {
		t.Fatalf("stored payment = %+v", got)
	}
	if p.ID != got.ID || p.Status != StatusProcessing {
		t.Fatalf("returned payment = %+v", p)
	}

	var entry map[string]any
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("log line %q: %v", logs.String(), err)
	}
	if entry["msg"] != "payment created" || entry["payment_id"] != p.ID.String() || entry["merchant_id"] != merchant.String() ||
		entry["amount"] != float64(1000) || entry["currency"] != "UAH" || entry["order_id"] != "  ord  " {
		t.Fatalf("log entry = %v", entry)
	}
}

func TestServiceCreateInvalidShortCircuits(t *testing.T) {
	st := &fakeStore{t: t}
	svc, _ := newTestService(t, st)
	_, err := svc.Create(context.Background(), uuid.New(), Input{Amount: 0, Currency: "uah", OrderID: ""})
	var verr *ValidationError
	if !errors.Is(err, ErrInvalid) || !errors.As(err, &verr) || len(verr.Violations) != 3 {
		t.Fatalf("err = %v, want ErrInvalid with three violations", err)
	}
	if len(st.created) != 0 {
		t.Fatal("store called for invalid input")
	}
}

func TestServiceCreateStoreFailureIsTryAgain(t *testing.T) {
	cause := errors.New("tx aborted")
	svc, _ := newTestService(t, &fakeStore{t: t, createErr: cause})
	_, err := svc.Create(context.Background(), uuid.New(), Input{Amount: 1, Currency: "USD", OrderID: "o"})
	if !errors.Is(err, ErrTryAgain) || !errors.Is(err, cause) {
		t.Fatalf("err = %v, want ErrTryAgain wrapping the cause", err)
	}
}

// Review R4: input the database refuses will be refused again, so it is
// not answered "try again".
func TestServiceCreateStoreRejectionIsNotTryAgain(t *testing.T) {
	cause := fmt.Errorf("%w: invalid byte sequence", ErrStoreRejected)
	svc, _ := newTestService(t, &fakeStore{t: t, createErr: cause})
	_, err := svc.Create(context.Background(), uuid.New(), Input{Amount: 1, Currency: "USD", OrderID: "o"})
	if errors.Is(err, ErrTryAgain) || !errors.Is(err, ErrStoreRejected) {
		t.Fatalf("err = %v, want ErrStoreRejected and not ErrTryAgain", err)
	}
}

func TestServiceGetMalformedIDIsNotFoundWithoutStore(t *testing.T) {
	st := &fakeStore{t: t}
	svc, _ := newTestService(t, st)
	for _, raw := range []string{"", "not-a-uuid", "01900000-0000-7000-8000-00000000000", strings.Repeat("a", 36)} {
		if _, err := svc.Get(context.Background(), uuid.New(), raw); !errors.Is(err, ErrNotFound) {
			t.Errorf("Get(%q) err = %v, want ErrNotFound", raw, err)
		}
	}
	if st.getCalls != 0 {
		t.Fatalf("store Get called %d times for malformed ids", st.getCalls)
	}
}

func TestServiceGetPassesMerchantScope(t *testing.T) {
	merchant, id := uuid.New(), uuid.New()
	st := &fakeStore{t: t, get: func(gotID, gotMerchant uuid.UUID) (Payment, error) {
		if gotID != id || gotMerchant != merchant {
			t.Fatalf("store Get(%s, %s), want (%s, %s)", gotID, gotMerchant, id, merchant)
		}
		return Payment{ID: id, MerchantID: merchant, Status: StatusSucceeded}, nil
	}}
	svc, _ := newTestService(t, st)
	p, err := svc.Get(context.Background(), merchant, id.String())
	if err != nil || p.Status != StatusSucceeded {
		t.Fatalf("Get = %+v, %v", p, err)
	}
}
