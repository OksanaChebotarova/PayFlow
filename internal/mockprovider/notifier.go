package mockprovider

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
)

// notifyTimeout bounds the single delivery attempt of a notification.
const notifyTimeout = 2 * time.Second

// HTTPNotifier sends {payment_id, outcome: succeeded} to PayFlow's
// notification intake once per payment id, right after a notify-mode
// acceptance. It makes exactly one delivery attempt, ignores the answer and
// never redelivers (SAD §6); redelivery is a test action.
type HTTPNotifier struct {
	state *State
	url   string
	http  *http.Client
}

// NewNotifier returns a notifier posting to url (PAYFLOW_MOCKPROVIDER_NOTIFY_URL).
// A nil client means a default one.
func NewNotifier(st *State, url string, client *http.Client) *HTTPNotifier {
	if client == nil {
		client = &http.Client{Timeout: notifyTimeout}
	}
	return &HTTPNotifier{state: st, url: url, http: client}
}

// Notify sends the success notification for paymentID asynchronously,
// unless one was already sent for it.
func (n *HTTPNotifier) Notify(paymentID uuid.UUID) {
	if !n.state.ClaimNotification(paymentID) {
		return
	}
	go n.send(paymentID)
}

func (n *HTTPNotifier) send(paymentID uuid.UUID) {
	body, _ := json.Marshal(map[string]string{"payment_id": paymentID.String(), "outcome": "succeeded"})
	ctx, cancel := context.WithTimeout(context.Background(), notifyTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, n.url, bytes.NewReader(body))
	if err != nil {
		slog.Error("notification not sent", "payment_id", paymentID, "error", err)
		return
	}
	req.Header.Set("Content-Type", "application/json")
	n.state.RecordNotificationSent(paymentID, n.state.Now())
	resp, err := n.http.Do(req)
	if err != nil {
		slog.Warn("notification delivery failed, not retried", "payment_id", paymentID, "error", err)
		return
	}
	_ = resp.Body.Close()
	slog.Info("notification delivered", "payment_id", paymentID, "http_status", resp.StatusCode)
}
