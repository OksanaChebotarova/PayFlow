//go:build integration

package merchant_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/OksanaChebotarova/PayFlow/internal/merchant"
	"github.com/OksanaChebotarova/PayFlow/internal/testutil"
)

func TestRepositoryGet(t *testing.T) {
	db := testutil.NewPostgres(t)
	repo := merchant.NewRepository(db.Pool)
	ctx := context.Background()

	for _, id := range []uuid.UUID{testutil.MerchantA, testutil.MerchantB} {
		m, err := repo.Get(ctx, id)
		if err != nil {
			t.Fatalf("Get(%s): %v", id, err)
		}
		if m.ID != id || m.Name == "" {
			t.Fatalf("Get(%s) = %+v", id, m)
		}
	}
	if _, err := repo.Get(ctx, uuid.Must(uuid.NewV7())); !errors.Is(err, merchant.ErrUnknownMerchant) {
		t.Fatalf("unknown id err = %v, want ErrUnknownMerchant", err)
	}

	db.Pool.Close()
	if _, err := repo.Get(ctx, testutil.MerchantA); err == nil || errors.Is(err, merchant.ErrUnknownMerchant) {
		t.Fatalf("closed pool err = %v, want a non-ErrUnknownMerchant failure", err)
	}
}
