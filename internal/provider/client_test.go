package provider

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestChargeClassification(t *testing.T) {
	paymentID := uuid.MustParse("01900000-0000-7000-8000-000000000001")
	req := ChargeRequest{PaymentID: paymentID, Amount: 1000, Currency: "UAH"}

	tests := []struct {
		name      string
		handler   http.HandlerFunc
		wantClass Class
		wantRef   string
		wantCode  int
	}{
		{
			name: "200 with reference is accepted",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"payment_id":"01900000-0000-7000-8000-000000000001","provider_reference":"ref-1"}`))
			},
			wantClass: Accepted, wantRef: "ref-1", wantCode: 200,
		},
		{
			name: "200 with empty object is retryable",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{}`))
			},
			wantClass: Retryable, wantCode: 200,
		},
		{
			name: "200 with invalid JSON is retryable",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{not json`))
			},
			wantClass: Retryable, wantCode: 200,
		},
		{
			name: "200 with empty reference is retryable",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"payment_id":"01900000-0000-7000-8000-000000000001","provider_reference":""}`))
			},
			wantClass: Retryable, wantCode: 200,
		},
		{
			name:      "503 is retryable",
			handler:   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusServiceUnavailable) },
			wantClass: Retryable, wantCode: 503,
		},
		{
			name:      "500 is retryable",
			handler:   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusInternalServerError) },
			wantClass: Retryable, wantCode: 500,
		},
		{
			name:      "400 is refused",
			handler:   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadRequest) },
			wantClass: Refused, wantCode: 400,
		},
		{
			name:      "422 is refused",
			handler:   func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusUnprocessableEntity) },
			wantClass: Refused, wantCode: 422,
		},
		{
			name: "connection closed without reply is retryable",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				conn, _, err := w.(http.Hijacker).Hijack()
				if err == nil {
					_ = conn.Close()
				}
			},
			wantClass: Retryable,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(tc.handler)
			defer srv.Close()
			c := NewClient(srv.URL, time.Second, nil)

			got, err := c.Charge(context.Background(), req)
			if err != nil {
				t.Fatalf("Charge err = %v", err)
			}
			if got.Class != tc.wantClass {
				t.Fatalf("class = %v (reason %q), want %v", got.Class, got.Reason, tc.wantClass)
			}
			if got.ProviderReference != tc.wantRef {
				t.Errorf("reference = %q, want %q", got.ProviderReference, tc.wantRef)
			}
			if got.StatusCode != tc.wantCode {
				t.Errorf("status code = %d, want %d", got.StatusCode, tc.wantCode)
			}
			if got.Class != Accepted && got.Reason == "" {
				t.Error("non-accepted attempt carries no reason")
			}
		})
	}
}

func TestChargeSendsContractRequest(t *testing.T) {
	paymentID := uuid.MustParse("01900000-0000-7000-8000-000000000002")
	var gotMethod, gotPath, gotCT string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotPath, gotCT = r.Method, r.URL.Path, r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&gotBody)
		_, _ = w.Write([]byte(`{"payment_id":"01900000-0000-7000-8000-000000000002","provider_reference":"r"}`))
	}))
	defer srv.Close()

	c := NewClient(srv.URL+"/", time.Second, nil)
	if _, err := c.Charge(context.Background(), ChargeRequest{PaymentID: paymentID, Amount: 42, Currency: "EUR"}); err != nil {
		t.Fatal(err)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/charges" {
		t.Fatalf("request = %s %s, want POST /v1/charges", gotMethod, gotPath)
	}
	if gotCT != "application/json" {
		t.Errorf("content type = %q", gotCT)
	}
	want := map[string]any{"payment_id": paymentID.String(), "amount": float64(42), "currency": "EUR"}
	if len(gotBody) != len(want) {
		t.Fatalf("body = %v, want exactly %v", gotBody, want)
	}
	for k, v := range want {
		if gotBody[k] != v {
			t.Errorf("body[%s] = %v, want %v", k, gotBody[k], v)
		}
	}
}

func TestChargeTimeoutIsRetryable(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-release:
		case <-r.Context().Done():
		}
	}))
	defer srv.Close()
	defer close(release)

	c := NewClient(srv.URL, 150*time.Millisecond, nil)
	start := time.Now()
	got, err := c.Charge(context.Background(), ChargeRequest{PaymentID: uuid.New(), Amount: 1, Currency: "UAH"})
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Charge err = %v", err)
	}
	if got.Class != Retryable {
		t.Fatalf("class = %v, want Retryable", got.Class)
	}
	if elapsed < 150*time.Millisecond || elapsed > 2*time.Second {
		t.Fatalf("gave up after %v, want ≈ 150ms", elapsed)
	}
}

func TestChargeConnectionRefusedIsRetryable(t *testing.T) {
	var lc net.ListenConfig
	lis, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := lis.Addr().String()
	_ = lis.Close()

	c := NewClient("http://"+addr, time.Second, nil)
	got, err := c.Charge(context.Background(), ChargeRequest{PaymentID: uuid.New(), Amount: 1, Currency: "UAH"})
	if err != nil {
		t.Fatalf("Charge err = %v", err)
	}
	if got.Class != Retryable {
		t.Fatalf("class = %v, want Retryable", got.Class)
	}
}

func TestChargeCallerCancelledReturnsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {}))
	defer srv.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := NewClient(srv.URL, time.Second, nil).Charge(ctx, ChargeRequest{PaymentID: uuid.New(), Amount: 1, Currency: "UAH"})
	if err == nil {
		t.Fatal("Charge with a cancelled caller context returned no error")
	}
}

func TestClassString(t *testing.T) {
	for c, want := range map[Class]string{Accepted: "accepted", Retryable: "retryable", Refused: "refused"} {
		if c.String() != want {
			t.Errorf("%d.String() = %q, want %q", c, c.String(), want)
		}
	}
}
