//go:build integration

package httpapi

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/OksanaChebotarova/PayFlow/internal/payment"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
	"github.com/OksanaChebotarova/PayFlow/internal/webhook"
)

func TestProviderNotificationOverDB(t *testing.T) {
	db := testutil.NewPostgres(t)
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := NewRouter(webhook.NewService(payment.NewService(payment.NewRepository(db.Pool), logger), logger))
	ctx := context.Background()
	status := func(id uuid.UUID) string {
		var s string
		if err := db.Pool.QueryRow(ctx, `SELECT status FROM payments WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	t.Run("AC-09 success notification recorded, then acknowledged", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		rec := postNotification(t, h, `{"payment_id":"`+id.String()+`","outcome":"succeeded"}`)
		if rec.Code != http.StatusNoContent || status(id) != "succeeded" {
			t.Fatalf("code %d, status %s", rec.Code, status(id))
		}
	})

	t.Run("AC-09b not recorded is not acknowledged; redelivery handled as first", func(t *testing.T) {
		id := testutil.InsertPayment(t, db.Pool, testutil.PaymentFixture{})
		body := `{"payment_id":"` + id.String() + `","outcome":"succeeded"}`

		// Make the outcome UPDATE fail while PayFlow keeps running.
		if _, err := db.Pool.Exec(ctx, `ALTER TABLE payments ADD CONSTRAINT test_block_outcome CHECK (status = 'processing') NOT VALID`); err != nil {
			t.Fatal(err)
		}
		rec := postNotification(t, h, body)
		if rec.Code != http.StatusServiceUnavailable || status(id) != "processing" {
			t.Fatalf("while broken: code %d, status %s", rec.Code, status(id))
		}

		if _, err := db.Pool.Exec(ctx, `ALTER TABLE payments DROP CONSTRAINT test_block_outcome`); err != nil {
			t.Fatal(err)
		}
		rec = postNotification(t, h, body)
		if rec.Code != http.StatusNoContent || status(id) != "succeeded" {
			t.Fatalf("redelivery: code %d, status %s", rec.Code, status(id))
		}
		rec = postNotification(t, h, body)
		if rec.Code != http.StatusNoContent || status(id) != "succeeded" {
			t.Fatalf("repeat after final: code %d, status %s", rec.Code, status(id))
		}
	})
}
