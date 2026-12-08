package grpcapi

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	"github.com/OksanaChebotarova/PayFlow/internal/merchant"
)

type fakeMerchants struct {
	known map[uuid.UUID]bool
	err   error
	calls int
}

func (f *fakeMerchants) Get(_ context.Context, id uuid.UUID) (merchant.Merchant, error) {
	f.calls++
	if f.err != nil {
		return merchant.Merchant{}, f.err
	}
	if !f.known[id] {
		return merchant.Merchant{}, merchant.ErrUnknownMerchant
	}
	return merchant.Merchant{ID: id, Name: "m"}, nil
}

func reasonOf(t *testing.T, err error) (codes.Code, string) {
	t.Helper()
	st, ok := status.FromError(err)
	if !ok {
		t.Fatalf("err %v is not a gRPC status", err)
	}
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			if info.GetDomain() != "payflow" {
				t.Errorf("ErrorInfo domain = %q, want payflow", info.GetDomain())
			}
			return st.Code(), info.GetReason()
		}
	}
	return st.Code(), ""
}

func TestMerchantInterceptor(t *testing.T) {
	known := uuid.MustParse("01900000-0000-7000-8000-00000000000a")
	paymentMethod := &grpc.UnaryServerInfo{FullMethod: "/payflow.v1.PaymentService/GetPayment"}

	tests := []struct {
		name       string
		md         metadata.MD
		lookupErr  error
		wantCode   codes.Code
		wantReason string
		wantLookup bool
	}{
		{"known merchant passes", metadata.Pairs(MerchantIDHeader, known.String()), nil, codes.OK, "", true},
		{"no metadata", nil, nil, codes.Unauthenticated, "MERCHANT_UNKNOWN", false},
		{"no merchant entry", metadata.Pairs("other", "x"), nil, codes.Unauthenticated, "MERCHANT_UNKNOWN", false},
		{"not a uuid", metadata.Pairs(MerchantIDHeader, "abc"), nil, codes.Unauthenticated, "MERCHANT_UNKNOWN", false},
		{"unknown merchant", metadata.Pairs(MerchantIDHeader, uuid.New().String()), nil, codes.Unauthenticated, "MERCHANT_UNKNOWN", true},
		{"two values", metadata.Pairs(MerchantIDHeader, known.String(), MerchantIDHeader, known.String()), nil, codes.Unauthenticated, "MERCHANT_UNKNOWN", false},
		{"lookup failure", metadata.Pairs(MerchantIDHeader, known.String()), errors.New("db down"), codes.Internal, "", true},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lookup := &fakeMerchants{known: map[uuid.UUID]bool{known: true}, err: tc.lookupErr}
			ctx := context.Background()
			if tc.md != nil {
				ctx = metadata.NewIncomingContext(ctx, tc.md)
			}
			var handlerCalled bool
			var gotMerchant uuid.UUID
			handler := func(ctx context.Context, _ any) (any, error) {
				handlerCalled = true
				gotMerchant, _ = merchantIDFrom(ctx)
				return "ok", nil
			}
			_, err := merchantInterceptor(lookup)(ctx, nil, paymentMethod, handler)

			if (lookup.calls > 0) != tc.wantLookup {
				t.Errorf("lookup calls = %d, want lookup=%v", lookup.calls, tc.wantLookup)
			}
			if tc.wantCode == codes.OK {
				if err != nil || !handlerCalled || gotMerchant != known {
					t.Fatalf("err=%v handler=%v merchant=%s", err, handlerCalled, gotMerchant)
				}
				return
			}
			if handlerCalled {
				t.Fatal("refused request reached the handler")
			}
			code, reason := reasonOf(t, err)
			if code != tc.wantCode || reason != tc.wantReason {
				t.Fatalf("status = %v/%q, want %v/%q", code, reason, tc.wantCode, tc.wantReason)
			}
		})
	}
}

func TestMerchantInterceptorSkipsOtherServices(t *testing.T) {
	lookup := &fakeMerchants{}
	called := false
	_, err := merchantInterceptor(lookup)(context.Background(), nil,
		&grpc.UnaryServerInfo{FullMethod: "/grpc.health.v1.Health/Check"},
		func(context.Context, any) (any, error) { called = true; return nil, nil })
	if err != nil || !called || lookup.calls != 0 {
		t.Fatalf("health call: err=%v called=%v lookups=%d", err, called, lookup.calls)
	}
}
