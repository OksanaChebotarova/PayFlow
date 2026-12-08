// Package grpcapi is the merchant-facing gRPC transport. It owns the server,
// its interceptors, and the only translation of domain sentinel errors into
// gRPC status codes.
package grpcapi

import (
	"context"

	"github.com/google/uuid"
	"google.golang.org/grpc"
	"google.golang.org/grpc/health"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/reflection"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
	"github.com/OksanaChebotarova/PayFlow/internal/payment"
)

// Payments is what the handlers need from internal/payment (implemented by
// *payment.Service).
type Payments interface {
	Create(ctx context.Context, merchantID uuid.UUID, in payment.Input) (payment.Payment, error)
	Get(ctx context.Context, merchantID uuid.UUID, rawID string) (payment.Payment, error)
}

// Deps are the domain services the gRPC server calls.
type Deps struct {
	Merchants MerchantLookup
	Payments  Payments
}

// NewServer builds the gRPC server with the PaymentService behind the
// merchant interceptor, the standard health service (reporting SERVING for
// "" and payflow.v1.PaymentService) and server reflection for grpcurl-style
// tooling.
func NewServer(deps Deps) *grpc.Server {
	srv := grpc.NewServer(grpc.ChainUnaryInterceptor(merchantInterceptor(deps.Merchants)))

	payflowv1.RegisterPaymentServiceServer(srv, &paymentServer{payments: deps.Payments})

	hs := health.NewServer()
	hs.SetServingStatus("", healthpb.HealthCheckResponse_SERVING)
	hs.SetServingStatus(payflowv1.PaymentService_ServiceDesc.ServiceName, healthpb.HealthCheckResponse_SERVING)
	healthpb.RegisterHealthServer(srv, hs)

	reflection.Register(srv)
	return srv
}

// paymentServer implements payflow.v1.PaymentService. The merchant id always
// comes from the interceptor-resolved context, never from a message.
type paymentServer struct {
	payflowv1.UnimplementedPaymentServiceServer
	payments Payments
}

// CreatePayment records a processing payment with its charge job (AC-01).
func (s *paymentServer) CreatePayment(ctx context.Context, req *payflowv1.CreatePaymentRequest) (*payflowv1.CreatePaymentResponse, error) {
	merchantID, ok := merchantIDFrom(ctx)
	if !ok {
		return nil, errMerchantUnknown()
	}
	p, err := s.payments.Create(ctx, merchantID, payment.Input{
		Amount:   req.GetAmount(),
		Currency: req.GetCurrency(),
		OrderID:  req.GetOrderId(),
	})
	if err != nil {
		return nil, toStatus(ctx, payflowv1.PaymentService_CreatePayment_FullMethodName, err)
	}
	return &payflowv1.CreatePaymentResponse{Payment: toProto(p)}, nil
}

// GetPayment reads one of the calling merchant's payments (AC-07). Malformed,
// unknown and foreign ids get the identical PAYMENT_NOT_FOUND (AC-06, AC-08).
func (s *paymentServer) GetPayment(ctx context.Context, req *payflowv1.GetPaymentRequest) (*payflowv1.GetPaymentResponse, error) {
	merchantID, ok := merchantIDFrom(ctx)
	if !ok {
		return nil, errMerchantUnknown()
	}
	p, err := s.payments.Get(ctx, merchantID, req.GetPaymentId())
	if err != nil {
		return nil, toStatus(ctx, payflowv1.PaymentService_GetPayment_FullMethodName, err)
	}
	return &payflowv1.GetPaymentResponse{Payment: toProto(p)}, nil
}

var statusToProto = map[payment.Status]payflowv1.PaymentStatus{
	payment.StatusProcessing: payflowv1.PaymentStatus_PAYMENT_STATUS_PROCESSING,
	payment.StatusSucceeded:  payflowv1.PaymentStatus_PAYMENT_STATUS_SUCCEEDED,
	payment.StatusDeclined:   payflowv1.PaymentStatus_PAYMENT_STATUS_DECLINED,
	payment.StatusFailed:     payflowv1.PaymentStatus_PAYMENT_STATUS_FAILED,
	payment.StatusUnknown:    payflowv1.PaymentStatus_PAYMENT_STATUS_UNKNOWN,
}

func toProto(p payment.Payment) *payflowv1.Payment {
	return &payflowv1.Payment{
		Id:       p.ID.String(),
		Status:   statusToProto[p.Status],
		Amount:   p.Amount,
		Currency: p.Currency,
		OrderId:  p.OrderID,
	}
}
