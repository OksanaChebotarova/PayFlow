//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
)

// notify delivers a provider notification body straight to PayFlow's intake
// and returns the HTTP status.
func (s *scenario) notify(body string) int {
	s.t.Helper()
	return s.doJSON(http.MethodPost, apiURL+"/v1/provider-notifications", body, 0, nil)
}

func notification(id, outcome string) string {
	return `{"payment_id":"` + id + `","outcome":"` + outcome + `"}`
}

// ignoredLogs returns the api's "notification_ignored" log entries with the
// given reason; id "" selects entries that name no payment id.
func (s *scenario) ignoredLogs(reason, id string) int {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := composeOutput(ctx, nil, "logs", "--no-color", "--no-log-prefix", "api")
	if err != nil {
		s.t.Fatalf("api logs: %v", err)
	}
	n := 0
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		var e map[string]any
		if json.Unmarshal(sc.Bytes(), &e) != nil || e["event"] != "notification_ignored" || e["reason"] != reason {
			continue
		}
		gotID, named := e["payment_id"]
		if (id == "" && !named) || (id != "" && gotID == id) {
			n++
		}
	}
	return n
}

// waitIgnoredLog waits until the api has logged n ignored notifications
// (log shipping through docker is asynchronous).
func (s *scenario) waitIgnoredLog(reason, id string, n int) {
	s.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for s.ignoredLogs(reason, id) < n {
		if time.Now().After(deadline) {
			s.t.Fatalf("no notification_ignored log with reason %q and payment_id %q", reason, id)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// createAccepted creates a payment in silent mode and waits until PayFlow
// has recorded the provider's acceptance, so only the test notifies.
func (s *scenario) createAccepted(prefix string) string {
	s.t.Helper()
	created, _ := s.create(MerchantA, 1200, "UAH", uniqueOrderID(prefix))
	id := created.GetPayment().GetId()
	deadline := time.Now().Add(5 * time.Second)
	for {
		var ref *string
		if err := stack.pool.QueryRow(context.Background(), `SELECT provider_reference FROM payments WHERE id = $1`, id).Scan(&ref); err != nil {
			s.t.Fatal(err)
		}
		if ref != nil {
			return id
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("acceptance for %s not recorded", id)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestNotificationRules(t *testing.T) {
	s := newScenario(t)
	s.setMode("silent")

	t.Run("AC-16 declined and failed become final", func(t *testing.T) {
		for outcome, want := range map[string]payflowv1.PaymentStatus{
			"declined": payflowv1.PaymentStatus_PAYMENT_STATUS_DECLINED,
			"failed":   payflowv1.PaymentStatus_PAYMENT_STATUS_FAILED,
		} {
			id := s.createAccepted("notify-" + outcome + "-")
			if code := s.notify(notification(id, outcome)); code != http.StatusNoContent {
				t.Fatalf("%s notification = %d, want 204", outcome, code)
			}
			if got := s.get(MerchantA, id).GetStatus(); got != want {
				t.Fatalf("after %s: %v", outcome, got)
			}
		}
	})

	t.Run("AC-12 a final payment keeps its status", func(t *testing.T) {
		id := s.createAccepted("notify-final-")
		if code := s.notify(notification(id, "declined")); code != http.StatusNoContent {
			t.Fatalf("first = %d", code)
		}
		for _, outcome := range []string{"succeeded", "declined"} {
			if code := s.notify(notification(id, outcome)); code != http.StatusNoContent {
				t.Fatalf("repeat %s = %d, want 204", outcome, code)
			}
			if got := s.get(MerchantA, id).GetStatus(); got != payflowv1.PaymentStatus_PAYMENT_STATUS_DECLINED {
				t.Fatalf("after repeat %s: %v, want DECLINED", outcome, got)
			}
		}
		s.waitIgnoredLog("already_final", id, 2)
	})

	t.Run("AC-11 unknown payment is acknowledged and logged with its id", func(t *testing.T) {
		id := uuid.Must(uuid.NewV7()).String()
		if code := s.notify(notification(id, "succeeded")); code != http.StatusNoContent {
			t.Fatalf("code = %d, want 204", code)
		}
		s.waitIgnoredLog("unknown_payment", id, 1)
		var n int
		if err := stack.pool.QueryRow(context.Background(), `SELECT count(*) FROM payments WHERE id = $1`, id).Scan(&n); err != nil || n != 0 {
			t.Fatalf("a payment exists for the unknown id (%d, %v)", n, err)
		}
	})

	t.Run("AC-17 malformed notifications change nothing", func(t *testing.T) {
		id := s.createAccepted("notify-malformed-")
		before := s.ignoredLogs("malformed", "")
		for _, body := range []string{`{}`, `not json`, `{"payment_id":"not-a-uuid","outcome":"succeeded"}`} {
			if code := s.notify(body); code != http.StatusNoContent {
				t.Fatalf("%q = %d, want 204", body, code)
			}
		}
		if code := s.notify(notification(id, "refunded")); code != http.StatusNoContent {
			t.Fatalf("refunded = %d, want 204", code)
		}
		if got := s.get(MerchantA, id).GetStatus(); got != payflowv1.PaymentStatus_PAYMENT_STATUS_PROCESSING {
			t.Fatalf("after malformed notifications: %v, want PROCESSING", got)
		}
		s.waitIgnoredLog("malformed", "", before+3)
		s.waitIgnoredLog("malformed", id, 1)

		// Finish the payment so the KPI check finds nothing left processing.
		if code := s.notify(notification(id, "succeeded")); code != http.StatusNoContent {
			t.Fatalf("closing notification = %d", code)
		}
	})
}
