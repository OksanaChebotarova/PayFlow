// Package grpcapi is the merchant-facing gRPC transport. It owns the server,
// its interceptors, and the only translation of domain sentinel errors into
// gRPC status codes.
package grpcapi

import (
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
)

// Deps are the domain services the gRPC server calls.
type Deps struct {
	Merchants MerchantLookup
}

// NewServer builds the gRPC server with the PaymentService behind the
// merchant interceptor, the standard health service (reporting SERVING for
// "" and payflow.v1.PaymentService) and server reflection for grpcurl-style
// tooling.
func NewServer(deps Deps) *grpc.Server {
	srv := grpc.NewServer(grpc.ChainUnaryInterceptor(merchantInterceptor(deps.Merchants)))

	payflowv1.RegisterPaymentServiceServer(srv, &paymentServer{})

	hs := health.NewServer()
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	hs.SetServingStatus(payflowv1.PaymentService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, hs)

	reflection.Register(srv)
	return srv
}

// paymentServer implements payflow.v1.PaymentService. RPCs not yet
// implemented answer Unimplemented.
type paymentServer struct {
	payflowv1.UnimplementedPaymentServiceServer
}
