package mockprovider

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"

	"github.com/google/uuid"
)

const (
	minAmount = 1
	maxAmount = 99_999_999_999
	maxBody   = 64 << 10
)

// chargeRequest mirrors ChargeRequest in provider.openapi.yaml. Pointers tell
// a missing field from a zero one.
type chargeRequest struct {
	PaymentID *string `json:"payment_id"`
	Amount    *int64  `json:"amount"`
	Currency  *string `json:"currency"`
}

type chargeAcceptance struct {
	PaymentID         string `json:"payment_id"`
	ProviderReference string `json:"provider_reference"`
}

// chargeHandler serves POST /v1/charges per the current mode.
func chargeHandler(st *State, n Notifier) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id, ok := decodeCharge(r.Body)
		if !ok {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		mode := st.recordAttempt(id)
		slog.Info("charge request received", "payment_id", id, "mode", string(mode))

		switch mode {
		case ModeUnavailable:
			w.WriteHeader(http.StatusServiceUnavailable)
		case ModeDrop:
			dropConnection(w)
		case ModeHang:
			st.charge(id)
			<-r.Context().Done()
			// Released by the client or by shutdown: still never reply, or net/http
			// would send an empty 200 for a recorded charge.
			dropConnection(w)
		case ModeNotify, ModeSilent:
			ref := st.charge(id)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(chargeAcceptance{PaymentID: id.String(), ProviderReference: ref})
			if mode == ModeNotify && n != nil {
				n.Notify(id)
			}
		}
	}
}

// decodeCharge strictly decodes and validates a ChargeRequest body.
func decodeCharge(body io.Reader) (uuid.UUID, bool) {
	dec := json.NewDecoder(io.LimitReader(body, maxBody))
	dec.DisallowUnknownFields()
	var req chargeRequest
	if err := dec.Decode(&req); err != nil {
		return uuid.Nil, false
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return uuid.Nil, false // trailing data after the object
	}
	if req.PaymentID == nil || req.Amount == nil || req.Currency == nil {
		return uuid.Nil, false
	}
	id, err := uuid.Parse(*req.PaymentID)
	if err != nil || id == uuid.Nil {
		return uuid.Nil, false
	}
	if *req.Amount < minAmount || *req.Amount > maxAmount {
		return uuid.Nil, false
	}
	switch *req.Currency {
	case "UAH", "USD", "EUR":
	default:
		return uuid.Nil, false
	}
	return id, true
}

// dropConnection closes the connection without writing a reply.
func dropConnection(w http.ResponseWriter) {
	hj, ok := w.(http.Hijacker)
	if !ok {
		panic(http.ErrAbortHandler)
	}
	conn, _, err := hj.Hijack()
	if err != nil {
		panic(http.ErrAbortHandler)
	}
	_ = conn.Close()
}
