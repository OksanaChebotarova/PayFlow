package mockprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type fakeNotifier struct {
	mu  sync.Mutex
	ids []uuid.UUID
}

func (f *fakeNotifier) Notify(id uuid.UUID) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ids = append(f.ids, id)
}

func (f *fakeNotifier) calls() []uuid.UUID {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]uuid.UUID(nil), f.ids...)
}

type harness struct {
	t      *testing.T
	srv    *httptest.Server
	state  *State
	notify *fakeNotifier
}

func newHarness(t *testing.T, mode Mode) *harness {
	t.Helper()
	st := NewState(mode, time.Now)
	n := &fakeNotifier{}
	srv := httptest.NewServer(NewRouter(st, n))
	t.Cleanup(srv.Close)
	return &harness{t: t, srv: srv, state: st, notify: n}
}

func chargeBody(id uuid.UUID) string {
	return `{"payment_id":"` + id.String() + `","amount":1000,"currency":"UAH"}`
}

// do sends a request with a client timeout; err is non-nil on transport failure.
func (h *harness) do(method, path, body string, timeout time.Duration) (int, []byte, error) {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, h.srv.URL+path, strings.NewReader(body))
	if err != nil {
		h.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, b, nil
}

func (h *harness) charge(id uuid.UUID) (int, acceptance) {
	h.t.Helper()
	code, body, err := h.do(http.MethodPost, "/v1/charges", chargeBody(id), 2*time.Second)
	if err != nil {
		h.t.Fatalf("charge: %v", err)
	}
	var acc acceptance
	if code == http.StatusOK {
		if err := json.Unmarshal(body, &acc); err != nil {
			h.t.Fatalf("acceptance body %q: %v", body, err)
		}
	}
	return code, acc
}

func (h *harness) setMode(mode string) int {
	h.t.Helper()
	code, _, err := h.do(http.MethodPut, "/control/mode", `{"mode":"`+mode+`"}`, time.Second)
	if err != nil {
		h.t.Fatal(err)
	}
	return code
}

type acceptance struct {
	PaymentID         string `json:"payment_id"`
	ProviderReference string `json:"provider_reference"`
}

type gotRecord struct {
	PaymentID         string  `json:"payment_id"`
	ChargeCount       int     `json:"charge_count"`
	ProviderReference *string `json:"provider_reference"`
	Attempts          []struct {
		ArrivedAt time.Time `json:"arrived_at"`
		Mode      string    `json:"mode"`
	} `json:"attempts"`
	NotificationSentAt *time.Time `json:"notification_sent_at"`
}

func (h *harness) record(id string) (int, gotRecord, map[string]json.RawMessage) {
	h.t.Helper()
	code, body, err := h.do(http.MethodGet, "/control/payments/"+id, "", time.Second)
	if err != nil {
		h.t.Fatal(err)
	}
	var rec gotRecord
	var raw map[string]json.RawMessage
	if code == http.StatusOK {
		if err := json.Unmarshal(body, &rec); err != nil {
			h.t.Fatalf("record body %q: %v", body, err)
		}
		_ = json.Unmarshal(body, &raw)
	}
	return code, rec, raw
}

func TestNotifyModeDedupesByPaymentID(t *testing.T) {
	h := newHarness(t, ModeNotify)
	id := uuid.New()
	var refs []string
	for range 3 {
		code, acc := h.charge(id)
		if code != http.StatusOK {
			t.Fatalf("code = %d, want 200", code)
		}
		if acc.PaymentID != id.String() || acc.ProviderReference == "" {
			t.Fatalf("acceptance = %+v", acc)
		}
		refs = append(refs, acc.ProviderReference)
	}
	if refs[0] != refs[1] || refs[1] != refs[2] {
		t.Fatalf("references differ across repeats: %v", refs)
	}
	_, rec, _ := h.record(id.String())
	if rec.ChargeCount != 1 {
		t.Errorf("charge_count = %d, want 1", rec.ChargeCount)
	}
	if rec.ProviderReference == nil || *rec.ProviderReference != refs[0] {
		t.Errorf("provider_reference = %v, want %q", rec.ProviderReference, refs[0])
	}
	if len(rec.Attempts) != 3 {
		t.Fatalf("attempts = %d, want 3", len(rec.Attempts))
	}
	for i, a := range rec.Attempts {
		if a.Mode != "notify" {
			t.Errorf("attempt %d mode = %q", i, a.Mode)
		}
		if i > 0 && a.ArrivedAt.Before(rec.Attempts[i-1].ArrivedAt) {
			t.Errorf("attempts not oldest first")
		}
	}
	if got := h.notify.calls(); len(got) != 3 || got[0] != id {
		t.Errorf("notifier calls = %v, want 3 calls for %s (the notifier dedupes)", got, id)
	}
}

func TestSilentModeAcceptsWithoutNotifying(t *testing.T) {
	h := newHarness(t, ModeSilent)
	id := uuid.New()
	if code, _ := h.charge(id); code != http.StatusOK {
		t.Fatalf("code = %d", code)
	}
	if got := h.notify.calls(); len(got) != 0 {
		t.Fatalf("notifier called in silent mode: %v", got)
	}
	_, rec, _ := h.record(id.String())
	if rec.ChargeCount != 1 || len(rec.Attempts) != 1 || rec.Attempts[0].Mode != "silent" {
		t.Fatalf("record = %+v", rec)
	}
}

func TestUnavailableModeAnswers503AndChargesNothing(t *testing.T) {
	h := newHarness(t, ModeUnavailable)
	id := uuid.New()
	code, body, err := h.do(http.MethodPost, "/v1/charges", chargeBody(id), time.Second)
	if err != nil || code != http.StatusServiceUnavailable || len(body) != 0 {
		t.Fatalf("answer = %d %q %v, want 503 without body", code, body, err)
	}
	_, rec, _ := h.record(id.String())
	if rec.ChargeCount != 0 || rec.ProviderReference != nil || len(rec.Attempts) != 1 || rec.Attempts[0].Mode != "unavailable" {
		t.Fatalf("record = %+v", rec)
	}
}

func TestDropModeClosesConnection(t *testing.T) {
	h := newHarness(t, ModeDrop)
	id := uuid.New()
	if _, _, err := h.do(http.MethodPost, "/v1/charges", chargeBody(id), time.Second); err == nil {
		t.Fatal("drop mode answered; want the connection closed without a reply")
	}
	_, rec, _ := h.record(id.String())
	if rec.ChargeCount != 0 || len(rec.Attempts) != 1 || rec.Attempts[0].Mode != "drop" {
		t.Fatalf("record = %+v", rec)
	}
}

func TestHangThenNotifyReturnsRememberedAcceptance(t *testing.T) {
	h := newHarness(t, ModeHang)
	id := uuid.New()
	start := time.Now()
	if _, _, err := h.do(http.MethodPost, "/v1/charges", chargeBody(id), 200*time.Millisecond); err == nil {
		t.Fatal("hang mode answered; want no reply until the client gives up")
	}
	if time.Since(start) < 200*time.Millisecond {
		t.Fatal("hang returned before the client timeout")
	}
	_, rec, _ := h.record(id.String())
	if rec.ChargeCount != 1 || rec.ProviderReference == nil {
		t.Fatalf("after hang record = %+v, want charged once with a reference", rec)
	}
	if got := h.notify.calls(); len(got) != 0 {
		t.Fatalf("notifier called in hang mode: %v", got)
	}

	if code := h.setMode("notify"); code != http.StatusNoContent {
		t.Fatalf("set mode = %d", code)
	}
	code, acc := h.charge(id)
	if code != http.StatusOK || acc.ProviderReference != *rec.ProviderReference {
		t.Fatalf("repeat answer = %d %+v, want the remembered reference %q", code, acc, *rec.ProviderReference)
	}
	_, rec, _ = h.record(id.String())
	if rec.ChargeCount != 1 || len(rec.Attempts) != 2 || rec.Attempts[0].Mode != "hang" || rec.Attempts[1].Mode != "notify" {
		t.Fatalf("record = %+v", rec)
	}
	if got := h.notify.calls(); len(got) != 1 || got[0] != id {
		t.Fatalf("notifier calls = %v, want one after the notify answer", got)
	}
}

func TestChargeRejectsInvalidBodies(t *testing.T) {
	h := newHarness(t, ModeNotify)
	id := uuid.New().String()
	bodies := map[string]string{
		"extra field":      `{"payment_id":"` + id + `","amount":1,"currency":"UAH","x":1}`,
		"lower-case":       `{"payment_id":"` + id + `","amount":1,"currency":"uah"}`,
		"amount zero":      `{"payment_id":"` + id + `","amount":0,"currency":"UAH"}`,
		"amount too big":   `{"payment_id":"` + id + `","amount":100000000000,"currency":"UAH"}`,
		"missing amount":   `{"payment_id":"` + id + `","currency":"UAH"}`,
		"bad payment id":   `{"payment_id":"nope","amount":1,"currency":"UAH"}`,
		"missing id":       `{"amount":1,"currency":"UAH"}`,
		"not json":         `{`,
		"trailing garbage": `{"payment_id":"` + id + `","amount":1,"currency":"UAH"} {}`,
	}
	for name, body := range bodies {
		t.Run(name, func(t *testing.T) {
			code, resp, err := h.do(http.MethodPost, "/v1/charges", body, time.Second)
			if err != nil || code != http.StatusBadRequest || len(resp) != 0 {
				t.Fatalf("answer = %d %q %v, want 400 without body", code, resp, err)
			}
		})
	}
	_, rec, _ := h.record(id)
	if rec.ChargeCount != 0 {
		t.Fatalf("charge_count = %d after invalid bodies", rec.ChargeCount)
	}
	if len(h.notify.calls()) != 0 {
		t.Fatal("notifier called for an invalid body")
	}
}

func TestControlMode(t *testing.T) {
	h := newHarness(t, ModeNotify)
	for _, m := range []string{"notify", "silent", "unavailable", "drop", "hang"} {
		if code := h.setMode(m); code != http.StatusNoContent {
			t.Errorf("set %q = %d, want 204", m, code)
		}
		if h.state.Mode() != Mode(m) {
			t.Errorf("mode = %q, want %q", h.state.Mode(), m)
		}
	}
	h.setMode("silent")
	if code := h.setMode("explode"); code != http.StatusBadRequest {
		t.Errorf("unknown mode = %d, want 400", code)
	}
	code, _, _ := h.do(http.MethodPut, "/control/mode", `not json`, time.Second)
	if code != http.StatusBadRequest {
		t.Errorf("unreadable body = %d, want 400", code)
	}
	if h.state.Mode() != ModeSilent {
		t.Errorf("mode changed to %q by a rejected request", h.state.Mode())
	}
}

func TestControlPaymentRecord(t *testing.T) {
	h := newHarness(t, ModeNotify)
	never := uuid.New()
	code, rec, raw := h.record(never.String())
	if code != http.StatusOK {
		t.Fatalf("never-seen code = %d", code)
	}
	if rec.PaymentID != never.String() || rec.ChargeCount != 0 || len(rec.Attempts) != 0 {
		t.Fatalf("never-seen record = %+v", rec)
	}
	for _, k := range []string{"provider_reference", "notification_sent_at"} {
		if string(raw[k]) != "null" {
			t.Errorf("%s = %s, want null", k, raw[k])
		}
	}
	if string(raw["attempts"]) != "[]" {
		t.Errorf("attempts = %s, want []", raw["attempts"])
	}
	if code, _, _ := h.record("not-a-uuid"); code != http.StatusBadRequest {
		t.Errorf("non-UUID code = %d, want 400", code)
	}

	id := uuid.New()
	h.charge(id)
	sentAt := time.Now()
	h.state.RecordNotificationSent(id, sentAt)
	_, rec, _ = h.record(id.String())
	if rec.NotificationSentAt == nil || !rec.NotificationSentAt.Equal(sentAt) {
		t.Errorf("notification_sent_at = %v, want %v", rec.NotificationSentAt, sentAt)
	}
}

func TestConcurrentRepeatsChargeOnce(t *testing.T) {
	h := newHarness(t, ModeSilent)
	id := uuid.New()
	const n = 20
	var wg sync.WaitGroup
	refs := make([]string, n)
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, h.srv.URL+"/v1/charges", bytes.NewBufferString(chargeBody(id)))
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			var acc acceptance
			_ = json.NewDecoder(resp.Body).Decode(&acc)
			refs[i] = acc.ProviderReference
		}()
	}
	wg.Wait()
	_, rec, _ := h.record(id.String())
	if rec.ChargeCount != 1 || len(rec.Attempts) != n {
		t.Fatalf("charge_count = %d attempts = %d, want 1 and %d", rec.ChargeCount, len(rec.Attempts), n)
	}
	for i, r := range refs {
		if r != *rec.ProviderReference {
			t.Fatalf("answer %d reference %q, want %q", i, r, *rec.ProviderReference)
		}
	}
}

func TestHealthz(t *testing.T) {
	h := newHarness(t, ModeNotify)
	code, body, err := h.do(http.MethodGet, "/healthz", "", time.Second)
	if err != nil || code != http.StatusOK || string(body) != `{"status":"ok"}` {
		t.Fatalf("healthz = %d %q %v", code, body, err)
	}
}

func TestParseMode(t *testing.T) {
	for _, m := range []string{"notify", "silent", "unavailable", "drop", "hang"} {
		if got, ok := ParseMode(m); !ok || string(got) != m {
			t.Errorf("ParseMode(%q) = %q, %v", m, got, ok)
		}
	}
	if _, ok := ParseMode("NOTIFY"); ok {
		t.Error(`ParseMode("NOTIFY") ok`)
	}
}
