package grpcapi

import (
	"context"
	"errors"
	"fmt"
	"net"
	"testing"

	"github.com/google/uuid"
	"google.golang.org/genproto/googleapis/rpc/errdetails"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
	"github.com/OksanaChebotarova/PayFlow/internal/payment"
)

var testMerchant = uuid.MustParse("01900000-0000-7000-8000-00000000000a")

// newTestClient serves deps over bufconn and returns a PaymentService client.
func newTestClient(t *testing.T, deps Deps) payflowv1.PaymentServiceClient {
	t.Helper()
	lis := bufconn.Listen(1 << 20)
	srv := NewServer(deps)
	go func() { _ = srv.Serve(lis) }()
	t.Cleanup(srv.Stop)
	conn, err := grpc.NewClient("passthrough:///bufnet",
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) { return lis.DialContext(ctx) }),
		grpc.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return payflowv1.NewPaymentServiceClient(conn)
}

func asMerchant(id uuid.UUID) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), MerchantIDHeader, id.String())
}

type fakePayments struct {
	createIn       payment.Input
	createMerchant uuid.UUID
	createCalls    int
	createErr      error
	getErr         error
	getPayment     payment.Payment
}

func (f *fakePayments) Create(_ context.Context, merchantID uuid.UUID, in payment.Input) (payment.Payment, error) {
	f.createCalls++
	f.createIn, f.createMerchant = in, merchantID
	if f.createErr != nil {
		return payment.Payment{}, f.createErr
	}
	return payment.Payment{ID: uuid.MustParse("01900000-0000-7000-8000-000000000001"), MerchantID: merchantID,
		Amount: in.Amount, Currency: in.Currency, OrderID: in.OrderID, Status: payment.StatusProcessing}, nil
}

func (f *fakePayments) Get(context.Context, uuid.UUID, string) (payment.Payment, error) {
	return f.getPayment, f.getErr
}

func deps(p *fakePayments) Deps {
	return Deps{Merchants: &fakeMerchants{known: map[uuid.UUID]bool{testMerchant: true}}, Payments: p}
}

func errorInfoReason(t *testing.T, st *status.Status) string {
	t.Helper()
	for _, d := range st.Details() {
		if info, ok := d.(*errdetails.ErrorInfo); ok {
			if info.GetDomain() != "payflow" {
				t.Errorf("domain = %q", info.GetDomain())
			}
			return info.GetReason()
		}
	}
	return ""
}

func TestCreatePaymentHappyPath(t *testing.T) {
	fp := &fakePayments{}
	c := newTestClient(t, deps(fp))
	resp, err := c.CreatePayment(asMerchant(testMerchant), &payflowv1.CreatePaymentRequest{Amount: 1000, Currency: "UAH", OrderId: " ord "})
	if err != nil {
		t.Fatalf("CreatePayment: %v", err)
	}
	if fp.createMerchant != testMerchant || fp.createIn != (payment.Input{Amount: 1000, Currency: "UAH", OrderID: " ord "}) {
		t.Fatalf("service got merchant %s input %+v", fp.createMerchant, fp.createIn)
	}
	p := resp.GetPayment()
	if p.GetId() != "01900000-0000-7000-8000-000000000001" || p.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_PROCESSING ||
		p.GetAmount() != 1000 || p.GetCurrency() != "UAH" || p.GetOrderId() != " ord " {
		t.Fatalf("payment = %v", p)
	}
}

func TestCreatePaymentInvalidListsEveryViolation(t *testing.T) {
	fp := &fakePayments{createErr: fmt.Errorf("wrapped: %w", payment.Input{Amount: 0, Currency: "uah", OrderID: ""}.Validate())}
	c := newTestClient(t, deps(fp))
	_, err := c.CreatePayment(asMerchant(testMerchant), &payflowv1.CreatePaymentRequest{})
	st := status.Convert(err)
	if st.Code() != codes.InvalidArgument || errorInfoReason(t, st) != "INVALID_PAYMENT" {
		t.Fatalf("status = %v / %q", st.Code(), errorInfoReason(t, st))
	}
	var br *errdetails.BadRequest
	for _, d := range st.Details() {
		if b, ok := d.(*errdetails.BadRequest); ok {
			br = b
		}
	}
	if br == nil {
		t.Fatal("no google.rpc.BadRequest detail")
	}
	want := [][2]string{
		{"amount", "amount must be a whole number of minor units from 1 to 99999999999"},
		{"currency", "currency must be one of UAH, USD, EUR"},
		{"order_id", "order id is required and may be at most 64 characters"},
	}
	got := br.GetFieldViolations()
	if len(got) != len(want) {
		t.Fatalf("violations = %v", got)
	}
	for i, w := range want {
		if got[i].GetField() != w[0] || got[i].GetDescription() != w[1] {
			t.Errorf("violation %d = %q %q, want %q %q", i, got[i].GetField(), got[i].GetDescription(), w[0], w[1])
		}
	}
}

func TestCreatePaymentErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantCode   codes.Code
		wantReason string
	}{
		{"try again", fmt.Errorf("%w: tx aborted", payment.ErrTryAgain), codes.Unavailable, "TRY_AGAIN"},
		{"unexpected", errors.New("pq: secret internals"), codes.Internal, ""},
		{"rejected by the store", fmt.Errorf("%w: 22021", payment.ErrStoreRejected), codes.Internal, ""},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			c := newTestClient(t, deps(&fakePayments{createErr: tc.err}))
			_, err := c.CreatePayment(asMerchant(testMerchant), &payflowv1.CreatePaymentRequest{Amount: 1, Currency: "UAH", OrderId: "o"})
			st := status.Convert(err)
			if st.Code() != tc.wantCode || errorInfoReason(t, st) != tc.wantReason {
				t.Fatalf("status = %v / %q, want %v / %q", st.Code(), errorInfoReason(t, st), tc.wantCode, tc.wantReason)
			}
			if tc.wantCode == codes.Internal && st.Message() != "internal error" {
				t.Fatalf("internal message leaks %q", st.Message())
			}
		})
	}
}

func TestCreatePaymentUnknownMerchantNeverReachesService(t *testing.T) {
	fp := &fakePayments{}
	c := newTestClient(t, deps(fp))
	_, err := c.CreatePayment(asMerchant(uuid.New()), &payflowv1.CreatePaymentRequest{Amount: 1, Currency: "UAH", OrderId: "o"})
	st := status.Convert(err)
	if st.Code() != codes.Unauthenticated || errorInfoReason(t, st) != "MERCHANT_UNKNOWN" {
		t.Fatalf("status = %v", st)
	}
	if _, err := c.CreatePayment(context.Background(), &payflowv1.CreatePaymentRequest{}); status.Code(err) != codes.Unauthenticated {
		t.Fatalf("no metadata = %v", err)
	}
	if fp.createCalls != 0 {
		t.Fatal("service called for an unidentified merchant")
	}
}
