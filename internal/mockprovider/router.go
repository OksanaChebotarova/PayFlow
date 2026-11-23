// Package mockprovider is the fake payment provider used in tests and the
// demo. It speaks only the provider HTTP contract (ADR-0001): a charge
// endpoint that deduplicates by payment id, behaviour modes switched through
// test-only /control routes (ADR-0007), and in-memory state. It never imports
// PayFlow's domain packages or touches its database.
package mockprovider

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
	"github.com/google/uuid"
)

// Notifier sends the success notification for an accepted charge request in
// notify mode. It is called on every notify-mode acceptance and must itself
// send at most once per payment id (State.ClaimNotification).
type Notifier interface {
	Notify(paymentID uuid.UUID)
}

// NewRouter builds the mock provider's HTTP handler over st. n may be nil
// (no notifications are sent).
func NewRouter(st *State, n Notifier) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	r.Post("/v1/charges", chargeHandler(st, n))
	r.Put("/control/mode", setModeHandler(st))
	r.Get("/control/payments/{payment_id}", paymentRecordHandler(st))
	return r
}
