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

// NewServer builds the gRPC server with the PaymentService, the standard
// health service (reporting SERVING for "" and payflow.v1.PaymentService) and
// server reflection for grpcurl-style tooling.
func NewServer() *grpc.Server {
	srv := grpc.NewServer()

	payflowv1.RegisterPaymentServiceServer(srv, &paymentServer{})

	hs := health.NewServer()
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	hs.SetServingStatus(payflowv1.PaymentService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, hs)

	reflection.Register(srv)
	return srv
}

// paymentServer implements payflow.v1.PaymentService. RPCs are added per
// roadmap step; until then every call answers Unimplemented.
type paymentServer struct {
	payflowv1.UnimplementedPaymentServiceServer
}
