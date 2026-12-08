package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/OksanaChebotarova/PayFlow/internal/webhook"
)

type fakeNotifications struct {
	result webhook.Result
	err    error
	body   []byte
}

func (f *fakeNotifications) Handle(_ context.Context, body []byte) (webhook.Result, error) {
	f.body = body
	return f.result, f.err
}

func postNotification(t *testing.T, h http.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/v1/provider-notifications", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	h.ServeHTTP(rec, req)
	return rec
}

func TestProviderNotificationStatusCodes(t *testing.T) {
	tests := []struct {
		name   string
		result webhook.Result
		err    error
		want   int
	}{
		{"applied", webhook.Applied, nil, http.StatusNoContent},
		{"malformed", webhook.IgnoredMalformed, nil, http.StatusNoContent},
		{"unknown payment", webhook.IgnoredUnknownPayment, nil, http.StatusNoContent},
		{"already final", webhook.IgnoredAlreadyFinal, nil, http.StatusNoContent},
		{"not recorded", 0, fmt.Errorf("%w: db down", webhook.ErrNotRecorded), http.StatusServiceUnavailable},
		{"unexpected", 0, errors.New("boom"), http.StatusInternalServerError},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			fn := &fakeNotifications{result: tc.result, err: tc.err}
			rec := postNotification(t, NewRouter(fn), `{"payment_id":"x","outcome":"succeeded"}`)
			if rec.Code != tc.want {
				t.Fatalf("status = %d, want %d", rec.Code, tc.want)
			}
			if rec.Body.Len() != 0 {
				t.Fatalf("body = %q, want none", rec.Body.String())
			}
			if string(fn.body) != `{"payment_id":"x","outcome":"succeeded"}` {
				t.Fatalf("handler got body %q", fn.body)
			}
		})
	}
}

func TestProviderNotificationOversizedBodyIsCapped(t *testing.T) {
	fn := &fakeNotifications{result: webhook.IgnoredMalformed}
	big := `{"payment_id":"` + strings.Repeat("a", 2*maxNotificationBody) + `"}`
	rec := postNotification(t, NewRouter(fn), big)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", rec.Code)
	}
	if len(fn.body) > maxNotificationBody {
		t.Fatalf("handler got %d bytes, cap is %d", len(fn.body), maxNotificationBody)
	}
}
