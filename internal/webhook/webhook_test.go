package webhook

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

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
)

type fakeApplier struct {
	err   error
	calls []call
}

type call struct {
	id      uuid.UUID
	outcome payment.Status
}

func (f *fakeApplier) ApplyOutcome(_ context.Context, id uuid.UUID, outcome payment.Status) error {
	f.calls = append(f.calls, call{id, outcome})
	return f.err
}

func TestParse(t *testing.T) {
	id := uuid.MustParse("01900000-0000-7000-8000-000000000001")
	tests := []struct {
		name    string
		body    string
		want    Notification
		wantErr bool
	}{
		{"succeeded", `{"payment_id":"` + id.String() + `","outcome":"succeeded"}`, Notification{id, payment.StatusSucceeded}, false},
		{"declined", `{"payment_id":"` + id.String() + `","outcome":"declined"}`, Notification{id, payment.StatusDeclined}, false},
		{"failed", `{"payment_id":"` + id.String() + `","outcome":"failed"}`, Notification{id, payment.StatusFailed}, false},
		{"extra field ignored", `{"payment_id":"` + id.String() + `","outcome":"succeeded","event_id":"e1"}`, Notification{id, payment.StatusSucceeded}, false},
		{"not json", `not json`, Notification{}, true},
		{"empty object", `{}`, Notification{}, true},
		{"no payment id", `{"outcome":"succeeded"}`, Notification{}, true},
		{"payment id not a uuid", `{"payment_id":"not-a-uuid","outcome":"succeeded"}`, Notification{}, true},
		{"payment id not a string", `{"payment_id":42,"outcome":"succeeded"}`, Notification{}, true},
		{"outcome refunded", `{"payment_id":"` + id.String() + `","outcome":"refunded"}`, Notification{}, true},
		{"outcome processing", `{"payment_id":"` + id.String() + `","outcome":"processing"}`, Notification{}, true},
		{"outcome unknown", `{"payment_id":"` + id.String() + `","outcome":"unknown"}`, Notification{}, true},
		{"outcome missing", `{"payment_id":"` + id.String() + `"}`, Notification{}, true},
		{"outcome upper case", `{"payment_id":"` + id.String() + `","outcome":"SUCCEEDED"}`, Notification{}, true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Parse([]byte(tc.body))
			if tc.wantErr {
				if !errors.Is(err, ErrMalformed) {
					t.Fatalf("err = %v, want ErrMalformed", err)
				}
				return
			}
			if err != nil || got != tc.want {
				t.Fatalf("Parse = %+v, %v; want %+v", got, err, tc.want)
			}
		})
	}
}

func TestParsedPaymentIDKeptForMalformedOutcome(t *testing.T) {
	id := uuid.New()
	got, err := Parse([]byte(`{"payment_id":"` + id.String() + `","outcome":"refunded"}`))
	if !errors.Is(err, ErrMalformed) || got.PaymentID != id {
		t.Fatalf("Parse = %+v, %v; want the named payment id kept for logging", got, err)
	}
}

func logEntries(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var m map[string]any
		if err := json.Unmarshal([]byte(line), &m); err != nil {
			t.Fatalf("log line %q: %v", line, err)
		}
		out = append(out, m)
	}
	return out
}

func TestHandle(t *testing.T) {
	id := uuid.MustParse("01900000-0000-7000-8000-000000000001")
	body := func(outcome string) string {
		return `{"payment_id":"` + id.String() + `","outcome":"` + outcome + `"}`
	}
	tests := []struct {
		name       string
		body       string
		applierErr error
		want       Result
		wantCalls  int
		wantEvent  string
		wantReason string
		wantID     bool // log carries payment_id
	}{
		{"AC-09 applied", body("succeeded"), nil, Applied, 1, "notification_applied", "", true},
		{"AC-16 declined applied", body("declined"), nil, Applied, 1, "notification_applied", "", true},
		{"AC-17 not json", `not json`, nil, IgnoredMalformed, 0, "notification_ignored", "malformed", false},
		{"AC-17 empty object", `{}`, nil, IgnoredMalformed, 0, "notification_ignored", "malformed", false},
		{"AC-17 bad outcome names id", body("refunded"), nil, IgnoredMalformed, 0, "notification_ignored", "malformed", true},
		{"AC-11 unknown payment", body("succeeded"), fmt.Errorf("wrap: %w", payment.ErrNotFound), IgnoredUnknownPayment, 1, "notification_ignored", "unknown_payment", true},
		{"AC-12 already final", body("failed"), fmt.Errorf("wrap: %w", payment.ErrAlreadyFinal), IgnoredAlreadyFinal, 1, "notification_ignored", "already_final", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var logs bytes.Buffer
			ap := &fakeApplier{err: tc.applierErr}
			svc := NewService(ap, slog.New(slog.NewJSONHandler(&logs, nil)))

			got, err := svc.Handle(context.Background(), []byte(tc.body))
			if err != nil || got != tc.want {
				t.Fatalf("Handle = %v, %v; want %v", got, err, tc.want)
			}
			if len(ap.calls) != tc.wantCalls {
				t.Fatalf("applier calls = %d, want %d", len(ap.calls), tc.wantCalls)
			}
			entries := logEntries(t, &logs)
			if len(entries) != 1 {
				t.Fatalf("log entries = %d (%v), want exactly 1", len(entries), entries)
			}
			e := entries[0]
			if e["event"] != tc.wantEvent {
				t.Errorf("event = %v, want %s", e["event"], tc.wantEvent)
			}
			if tc.wantReason != "" && e["reason"] != tc.wantReason {
				t.Errorf("reason = %v, want %s", e["reason"], tc.wantReason)
			}
			if gotID, ok := e["payment_id"]; ok != tc.wantID || (ok && gotID != id.String()) {
				t.Errorf("payment_id = %v (present %v), want present=%v", gotID, ok, tc.wantID)
			}
		})
	}
}

func TestHandleStoreFailureIsNotRecorded(t *testing.T) {
	var logs bytes.Buffer
	cause := errors.New("db down")
	svc := NewService(&fakeApplier{err: cause}, slog.New(slog.NewJSONHandler(&logs, nil)))
	_, err := svc.Handle(context.Background(), []byte(`{"payment_id":"`+uuid.NewString()+`","outcome":"succeeded"}`))
	if !errors.Is(err, ErrNotRecorded) || !errors.Is(err, cause) {
		t.Fatalf("err = %v, want ErrNotRecorded wrapping the cause", err)
	}
	for _, e := range logEntries(t, &logs) {
		if e["event"] == "notification_ignored" {
			t.Fatalf("store failure logged as ignored: %v", e)
		}
	}
}

func TestResultString(t *testing.T) {
	for r, want := range map[Result]string{
		Applied: "applied", IgnoredMalformed: "malformed", IgnoredUnknownPayment: "unknown_payment", IgnoredAlreadyFinal: "already_final",
	} {
		if r.String() != want {
			t.Errorf("%d.String() = %q, want %q", r, r.String(), want)
		}
	}
}
