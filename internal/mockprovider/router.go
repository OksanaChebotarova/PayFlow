// Package mockprovider is the fake payment provider used in tests and the
// demo. Scripted scenarios (success, decline, timeout, delay,
// timeout-but-charged) are added by the roadmap steps that need them.
package mockprovider

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// NewRouter builds the mock provider's HTTP handler.
func NewRouter() http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Get("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	return r
}
