package mockprovider

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type receiver struct {
	mu     sync.Mutex
	bodies []map[string]any
	at     []time.Time
	status int
	srv    *httptest.Server
}

func newReceiver(t *testing.T, status int) *receiver {
	t.Helper()
	rc := &receiver{status: status}
	rc.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		rc.mu.Lock()
		if r.Method == http.MethodPost && r.URL.Path == "/v1/provider-notifications" {
			rc.bodies = append(rc.bodies, body)
			rc.at = append(rc.at, time.Now())
		}
		rc.mu.Unlock()
		w.WriteHeader(rc.status)
	}))
	t.Cleanup(rc.srv.Close)
	return rc
}

func (rc *receiver) received() ([]map[string]any, []time.Time) {
	rc.mu.Lock()
	defer rc.mu.Unlock()
	return append([]map[string]any(nil), rc.bodies...), append([]time.Time(nil), rc.at...)
}

func (rc *receiver) waitFor(t *testing.T, n int, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if b, _ := rc.received(); len(b) >= n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	b, _ := rc.received()
	t.Fatalf("received %d notifications within %v, want %d", len(b), within, n)
}

func newNotifyHarness(t *testing.T, mode Mode, receiverStatus int) (*harness, *receiver) {
	t.Helper()
	rc := newReceiver(t, receiverStatus)
	st := NewState(mode, time.Now)
	n := NewNotifier(st, rc.srv.URL+"/v1/provider-notifications", nil)
	srv := httptest.NewServer(NewRouter(st, n))
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, state: st}, rc
}

func TestNotifierSendsOnceWithinOneSecond(t *testing.T) {
	h, rc := newNotifyHarness(t, ModeNotify, http.StatusNoContent)
	id := uuid.New()
	accepted := time.Now()
	h.charge(id)
	rc.waitFor(t, 1, time.Second)

	bodies, at := rc.received()
	if bodies[0]["payment_id"] != id.String() || bodies[0]["outcome"] != "succeeded" || len(bodies[0]) != 2 {
		t.Fatalf("notification body = %v", bodies[0])
	}
	if at[0].Sub(accepted) > time.Second {
		t.Fatalf("sent %v after acceptance, want ≤ 1s", at[0].Sub(accepted))
	}

	h.charge(id) // repeat acceptance
	time.Sleep(200 * time.Millisecond)
	if b, _ := rc.received(); len(b) != 1 {
		t.Fatalf("repeat acceptance sent %d notifications in total, want 1", len(b))
	}
	_, rec, _ := h.record(id.String())
	if rec.NotificationSentAt == nil || rec.NotificationSentAt.Before(accepted) {
		t.Fatalf("notification_sent_at = %v", rec.NotificationSentAt)
	}
}

func TestNotifierSilentSendsNothing(t *testing.T) {
	h, rc := newNotifyHarness(t, ModeSilent, http.StatusNoContent)
	id := uuid.New()
	h.charge(id)
	time.Sleep(200 * time.Millisecond)
	if b, _ := rc.received(); len(b) != 0 {
		t.Fatalf("silent mode sent %v", b)
	}
	if _, rec, _ := h.record(id.String()); rec.NotificationSentAt != nil {
		t.Fatalf("notification_sent_at = %v, want null", rec.NotificationSentAt)
	}
}

func TestNotifierNeverRetries(t *testing.T) {
	h, rc := newNotifyHarness(t, ModeNotify, http.StatusServiceUnavailable)
	id := uuid.New()
	h.charge(id)
	rc.waitFor(t, 1, time.Second)
	time.Sleep(300 * time.Millisecond)
	if b, _ := rc.received(); len(b) != 1 {
		t.Fatalf("503 receiver got %d deliveries, want exactly 1", len(b))
	}
}

func TestNotifierAfterHangThenNotify(t *testing.T) {
	h, rc := newNotifyHarness(t, ModeHang, http.StatusNoContent)
	id := uuid.New()
	_, _, _ = h.do(http.MethodPost, "/v1/charges", chargeBody(id), 100*time.Millisecond)
	time.Sleep(100 * time.Millisecond)
	if b, _ := rc.received(); len(b) != 0 {
		t.Fatalf("hang sent %v", b)
	}
	h.setMode("notify")
	h.charge(id)
	rc.waitFor(t, 1, time.Second)
}

func TestNotifierReceiverDown(t *testing.T) {
	st := NewState(ModeNotify, time.Now)
	n := NewNotifier(st, "http://127.0.0.1:1/v1/provider-notifications", nil)
	srv := httptest.NewServer(NewRouter(st, n))
	t.Cleanup(srv.Close)
	h := &harness{t: t, srv: srv, state: st}
	id := uuid.New()
	if code, _ := h.charge(id); code != http.StatusOK {
		t.Fatalf("charge = %d; a failed notification must not change the answer", code)
	}
}
