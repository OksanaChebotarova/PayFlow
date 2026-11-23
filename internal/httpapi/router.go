// Package httpapi is the HTTP transport of the api binary: the provider
// notification intake and the liveness endpoint. It answers with plain HTTP
// status codes.
package httpapi

import (
	"net/http"

	"github.com/go-chi/chi/v5"
	"github.com/go-chi/chi/v5/middleware"
)

// NewRouter builds the api binary's HTTP handler: the provider
// notification intake and the liveness probe.
func NewRouter(notifications NotificationHandler) http.Handler {
	r := chi.NewRouter()
	r.Use(middleware.Recoverer)
	r.Get("/healthz", Healthz)
	r.Post("/v1/provider-notifications", providerNotifications(notifications))
	return r
}

// Healthz is the liveness probe: 200 while the process serves HTTP.
func Healthz(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(`{"status":"ok"}`))
}
