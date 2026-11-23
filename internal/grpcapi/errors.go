package grpcapi

import (
	"context"
	"errors"
	"log/slog"

	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/protoadapt"

	"github.com/OksanaChebotarova/PayFlow/internal/merchant"
	"github.com/OksanaChebotarova/PayFlow/internal/payment"
)

// errorDomain is the google.rpc.ErrorInfo domain of every PayFlow error.
const errorDomain = "payflow"

// Stable ErrorInfo reasons (contract: never renamed or repurposed).
const (
	reasonMerchantUnknown = "MERCHANT_UNKNOWN"
	reasonInvalidPayment  = "INVALID_PAYMENT"
	reasonTryAgain        = "TRY_AGAIN"
	reasonPaymentNotFound = "PAYMENT_NOT_FOUND"
)

// statusWithReason builds a status carrying ErrorInfo{domain, reason} and
// any extra details.
func statusWithReason(code codes.Code, msg, reason string, extra ...protoadapt.MessageV1) *status.Status {
	st := status.New(code, msg)
	details := append([]protoadapt.MessageV1{&errdetails.ErrorInfo{Domain: errorDomain, Reason: reason}}, extra...)
	withInfo, err := st.WithDetails(details...)
	if err != nil {
		return st
	}
	return withInfo
}

func errMerchantUnknown() error {
	return statusWithReason(codes.Unauthenticated, "merchant unknown", reasonMerchantUnknown).Err()
}

func errInternal() error {
	return status.Error(codes.Internal, "internal error")
}

// toStatus is the only translation of domain sentinel errors into gRPC
// statuses (repo ADR-0004). Unexpected errors are logged and answered as a
// generic INTERNAL, never leaking their text.
func toStatus(ctx context.Context, method string, err error) error {
	var verr *payment.ValidationError
	switch {
	case errors.As(err, &verr):
		br := &errdetails.BadRequest{}
		for _, v := range verr.Violations {
			br.FieldViolations = append(br.FieldViolations,
				&errdetails.BadRequest_FieldViolation{Field: v.Field, Description: v.Description})
		}
		return statusWithReason(codes.InvalidArgument, "invalid payment", reasonInvalidPayment, br).Err()
	case errors.Is(err, payment.ErrNotFound):
		// One fixed message and no payment id, so the answer is byte-identical
		// for malformed, unknown and foreign ids.
		return statusWithReason(codes.NotFound, "payment not found", reasonPaymentNotFound).Err()
	case errors.Is(err, payment.ErrTryAgain):
		slog.WarnContext(ctx, "payment not recorded, client told to try again", "method", method, "error", err)
		return statusWithReason(codes.Unavailable, "payment could not be recorded, try again", reasonTryAgain).Err()
	case errors.Is(err, merchant.ErrUnknownMerchant):
		return errMerchantUnknown()
	default:
		slog.ErrorContext(ctx, "request failed", "method", method, "error", err)
		return errInternal()
	}
}
