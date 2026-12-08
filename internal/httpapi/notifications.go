package httpapi

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/OksanaChebotarova/PayFlow/internal/webhook"
)

// maxNotificationBody caps how much of a notification body is read; a longer
// body is truncated and then ignored as malformed.
const maxNotificationBody = 64 << 10

// NotificationHandler handles one provider notification body (implemented by
// *webhook.Service).
type NotificationHandler interface {
	Handle(ctx context.Context, body []byte) (webhook.Result, error)
}

// providerNotifications serves POST /v1/provider-notifications: 204 once the
// effect is recorded or the notification is deliberately ignored, 503 when
// the effect could not be recorded (AC-09b), 500 on anything else. No body.
// Unauthenticated until roadmap step 6 (accepted debt, local-only stack).
func providerNotifications(h NotificationHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(io.LimitReader(r.Body, maxNotificationBody))
		if err != nil {
			slog.WarnContext(r.Context(), "notification body unreadable", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		_, err = h.Handle(r.Context(), body)
		switch {
		case err == nil:
			w.WriteHeader(http.StatusNoContent)
		case errors.Is(err, webhook.ErrNotRecorded):
			slog.WarnContext(r.Context(), "notification not recorded, not acknowledged", "error", err)
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			slog.ErrorContext(r.Context(), "notification failed", "error", err)
			w.WriteHeader(http.StatusInternalServerError)
		}
	}
}
