// Package provider is PayFlow's HTTP client for the payment provider. It
// delivers a charge request keyed by the payment id and classifies every
// possible answer as accepted, retryable or refused (SAD §6). It knows only
// the provider HTTP contract — not the payment domain, not the mock.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
)

// maxBody bounds how much of an acceptance body is read.
const maxBody = 64 << 10

// Class is what the worker may safely do after one delivery attempt.
type Class int

// Attempt classes.
const (
	// Retryable: connection failure, timeout, 5xx, or a 2xx without a
	// readable provider reference. Deliver the same request again later.
	Retryable Class = iota
	// Accepted: 2xx with a provider reference (first time or a repeat).
	Accepted
	// Refused: 4xx — the provider refuses the request as invalid. Never retried.
	Refused
)

func (c Class) String() string {
	switch c {
	case Accepted:
		return "accepted"
	case Refused:
		return "refused"
	default:
		return "retryable"
	}
}

// ChargeRequest is the body of POST /v1/charges. The payment id is the
// provider's deduplication key (ADR-0006).
type ChargeRequest struct {
	PaymentID uuid.UUID `json:"payment_id"`
	Amount    int64     `json:"amount"`
	Currency  string    `json:"currency"`
}

type chargeAcceptance struct {
	PaymentID         string `json:"payment_id"`
	ProviderReference string `json:"provider_reference"`
}

// Attempt is the classified result of one delivery attempt.
type Attempt struct {
	Class             Class
	ProviderReference string // set when Class == Accepted
	StatusCode        int    // 0 when no HTTP answer came back
	Reason            string // short, loggable cause when not accepted
}

// Client delivers charge requests to one provider.
type Client struct {
	baseURL string
	timeout time.Duration
	http    *http.Client
}

// NewClient returns a client for the provider at baseURL. timeout bounds
// each attempt (PAYFLOW_PROVIDER_TIMEOUT); a nil httpClient means a default one.
func NewClient(baseURL string, timeout time.Duration, httpClient *http.Client) *Client {
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: strings.TrimRight(baseURL, "/"), timeout: timeout, http: httpClient}
}

// Charge delivers req once and classifies the answer. The error is non-nil
// only when the caller's ctx is done (or the request cannot be built): then
// no attempt was classified and nothing should be recorded.
func (c *Client) Charge(ctx context.Context, req ChargeRequest) (Attempt, error) {
	if err := ctx.Err(); err != nil {
		return Attempt{}, err
	}
	body, err := json.Marshal(req)
	if err != nil {
		return Attempt{}, fmt.Errorf("provider: encode charge request: %w", err)
	}
	attemptCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	httpReq, err := http.NewRequestWithContext(attemptCtx, http.MethodPost, c.baseURL+"/v1/charges", bytes.NewReader(body))
	if err != nil {
		return Attempt{}, fmt.Errorf("provider: build charge request: %w", err)
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.http.Do(httpReq)
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return Attempt{}, ctxErr
		}
		return Attempt{Class: Retryable, Reason: "request failed: " + err.Error()}, nil
	}
	defer resp.Body.Close()
	return classify(resp), nil
}

func classify(resp *http.Response) Attempt {
	code := resp.StatusCode
	switch {
	case code >= 200 && code < 300:
		raw, err := io.ReadAll(io.LimitReader(resp.Body, maxBody))
		if err != nil {
			return Attempt{Class: Retryable, StatusCode: code, Reason: "acceptance body unreadable: " + err.Error()}
		}
		var acc chargeAcceptance
		if err := json.Unmarshal(raw, &acc); err != nil {
			return Attempt{Class: Retryable, StatusCode: code, Reason: "acceptance body is not valid JSON"}
		}
		if acc.ProviderReference == "" {
			return Attempt{Class: Retryable, StatusCode: code, Reason: "acceptance carries no provider reference"}
		}
		return Attempt{Class: Accepted, StatusCode: code, ProviderReference: acc.ProviderReference}
	case code >= 400 && code < 500:
		return Attempt{Class: Refused, StatusCode: code, Reason: fmt.Sprintf("provider refused the request (%d)", code)}
	default:
		return Attempt{Class: Retryable, StatusCode: code, Reason: fmt.Sprintf("provider answered %d", code)}
	}
}
