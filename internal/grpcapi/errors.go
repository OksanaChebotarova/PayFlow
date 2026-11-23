package grpcapi

import (
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// errorDomain is the google.rpc.ErrorInfo domain of every PayFlow error.
const errorDomain = "payflow"

// Stable ErrorInfo reasons (contract: never renamed or repurposed).
const (
	reasonMerchantUnknown = "MERCHANT_UNKNOWN"
)

// statusWithReason builds a status carrying ErrorInfo{domain, reason}.
func statusWithReason(code codes.Code, msg, reason string) *status.Status {
	st := status.New(code, msg)
	withInfo, err := st.WithDetails(&errdetails.ErrorInfo{Domain: errorDomain, Reason: reason})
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
