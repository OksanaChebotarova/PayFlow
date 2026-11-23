package grpcapi

import (
	"context"
	"errors"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/metadata"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
	"github.com/OksanaChebotarova/PayFlow/internal/merchant"
)

// MerchantIDHeader is the gRPC metadata key carrying the merchant identifier
// (ADR-0002). Step 3 replaces it with an API key in `authorization`.
const MerchantIDHeader = "x-payflow-merchant-id"

// MerchantLookup resolves a merchant identifier (implemented by
// *merchant.Repository).
type MerchantLookup interface {
	Get(ctx context.Context, id uuid.UUID) (merchant.Merchant, error)
}

type merchantKey struct{}

// merchantIDFrom returns the merchant the interceptor resolved for ctx.
func merchantIDFrom(ctx context.Context) (uuid.UUID, bool) {
	id, ok := ctx.Value(merchantKey{}).(uuid.UUID)
	return id, ok
}

var paymentServicePrefix = "/" + payflowv1.PaymentService_ServiceDesc.ServiceName + "/"

// merchantInterceptor refuses every PaymentService call whose merchant
// identifier is missing, ambiguous, malformed or unknown before any handler
// runs (AC-05), and puts the resolved merchant id in the context. Other
// services (health, reflection) pass through untouched.
func merchantInterceptor(merchants MerchantLookup) grpc.UnaryServerInterceptor {
	return func(ctx context.Context, req any, info *grpc.UnaryServerInfo, handler grpc.UnaryHandler) (any, error) {
		if !strings.HasPrefix(info.FullMethod, paymentServicePrefix) {
			return handler(ctx, req)
		}
		md, _ := metadata.FromIncomingContext(ctx)
		values := md.Get(MerchantIDHeader)
		if len(values) != 1 {
			return nil, errMerchantUnknown()
		}
		id, err := uuid.Parse(values[0])
		if err != nil {
			return nil, errMerchantUnknown()
		}
		m, err := merchants.Get(ctx, id)
		if errors.Is(err, merchant.ErrUnknownMerchant) {
			return nil, errMerchantUnknown()
		}
		if err != nil {
			slog.ErrorContext(ctx, "merchant lookup failed", "merchant_id", id, "method", info.FullMethod, "error", err)
			return nil, errInternal()
		}
		return handler(context.WithValue(ctx, merchantKey{}, m.ID), req)
	}
}
