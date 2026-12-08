package mockprovider

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

// setModeHandler serves PUT /control/mode.
func setModeHandler(st *State) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Mode string `json:"mode"`
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&body); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mode, ok := ParseMode(body.Mode)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		st.SetMode(mode)
		w.WriteHeader(http.StatusNoContent)
	}
}

type attemptJSON struct {
	ArrivedAt time.Time `json:"arrived_at"`
	Mode      Mode      `json:"mode"`
}

type recordJSON struct {
	PaymentID          string        `json:"payment_id"`
	ChargeCount        int           `json:"charge_count"`
	ProviderReference  *string       `json:"provider_reference"`
	Attempts           []attemptJSON `json:"attempts"`
	NotificationSentAt *time.Time    `json:"notification_sent_at"`
}

// paymentRecordHandler serves GET /control/payments/{payment_id}.
func paymentRecordHandler(st *State) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, err := uuid.Parse(chi.URLParam(r, "payment_id"))
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		rec := st.Record(id)
		out := recordJSON{
			PaymentID:   id.String(),
			ChargeCount: rec.ChargeCount,
			Attempts:    make([]attemptJSON, 0, len(rec.Attempts)),
		}
		if rec.ProviderReference != "" {
			out.ProviderReference = &rec.ProviderReference
		}
		if !rec.NotificationSentAt.IsZero() {
			out.NotificationSentAt = &rec.NotificationSentAt
		}
		for _, a := range rec.Attempts {
			out.Attempts = append(out.Attempts, attemptJSON(a))
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(out)
	}
}
