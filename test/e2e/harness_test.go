//go:build e2e

// Package e2e runs end-to-end scenarios against the docker compose stack
// (ADR-0008): the same compose file, images and wiring as the demo.
//
//	make test-e2e
//
// By default the suite recreates the stack from an empty, migrated, seeded
// database (`docker compose down -v`, `up --build -d`) under its own compose
// project (payflow-e2e), so it never touches the demo stack's volume, and
// tears it down at the end. The ports are fixed, so it refuses to start while
// anything (e.g. the demo stack) holds them. PAYFLOW_E2E_REUSE_STACK=1 runs
// against a stack that is already up (the default compose project unless
// PAYFLOW_E2E_PROJECT names one); PAYFLOW_E2E_KEEP_STACK=1 leaves the stack
// running afterwards; PAYFLOW_E2E_COMPOSE_FILES adds comma-separated compose
// override files (CI uses it for the build cache); PAYFLOW_E2E_LATENCY=1
// enables the latency scenario. Scenarios run sequentially: the ports are
// fixed and the mock's mode is global (ADR-0007).
package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	healthpb "google.golang.org/grpc/health/grpc_health_v1"
	"google.golang.org/grpc/metadata"

	payflowv1 "github.com/OksanaChebotarova/PayFlow/gen/payflow/v1"
)

// Addresses published by docker-compose.yml (loopback only).
const (
	grpcAddr = "127.0.0.1:9090"
	apiURL   = "http://127.0.0.1:8080"
	mockURL  = "http://127.0.0.1:8081"
	dbURL    = "postgres://payflow:payflow@127.0.0.1:5432/payflow?sslmode=disable" //nolint:gosec // local compose dev credentials (docker-compose.yml)

	readyTimeout = 4 * time.Minute
	// clockSlack absorbs skew between the host clock (create ack) and the
	// container clock (mock timestamps).
	clockSlack = 150 * time.Millisecond
	// keepProcessingPrefix marks payments a scenario deliberately leaves
	// processing; the KPI check skips them (test-plan §E2E data).
	keepProcessingPrefix = "keep-processing-"
)

// The seed merchants (internal/seed/merchants.sql).
var (
	MerchantA = uuid.MustParse("01900000-0000-7000-8000-00000000000a")
	MerchantB = uuid.MustParse("01900000-0000-7000-8000-00000000000b")
)

// e2eProject is the compose project of a stack the suite creates itself.
const e2eProject = "payflow-e2e"

// publishedPorts are the loopback ports docker-compose.yml publishes.
var publishedPorts = []string{"127.0.0.1:5432", "127.0.0.1:9090", "127.0.0.1:8080", "127.0.0.1:8081"}

var stack struct {
	root    string
	project string   // compose project; "" = compose's default (the demo's)
	files   []string // compose files, base first
	client  payflowv1.PaymentServiceClient
	pool    *pgxpool.Pool

	mu      sync.Mutex
	created []string // payment ids created by the suite (KPI check)
}

func TestMain(m *testing.M) { os.Exit(runSuite(m)) }

func runSuite(m *testing.M) int {
	root, err := filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	stack.root = root
	stack.files = []string{filepath.Join(root, "docker-compose.yml")}
	for _, f := range strings.Split(os.Getenv("PAYFLOW_E2E_COMPOSE_FILES"), ",") {
		if f = strings.TrimSpace(f); f != "" {
			stack.files = append(stack.files, filepath.Join(root, f))
		}
	}
	reuse := os.Getenv("PAYFLOW_E2E_REUSE_STACK") == "1"
	stack.project = os.Getenv("PAYFLOW_E2E_PROJECT")
	if stack.project == "" && !reuse {
		stack.project = e2eProject
	}

	if !reuse {
		// A stack a previous run left behind (go test timeout, a panic,
		// PAYFLOW_E2E_KEEP_STACK=1) holds the ports; remove it first so only a
		// stack of another project makes the probe refuse. Only the suite's own
		// project is removed unprobed: an overridden project might be the demo.
		if stack.project == e2eProject {
			_ = compose("down", "-v", "--remove-orphans")
		}
		if err := portsFree(); err != nil {
			fmt.Fprintln(os.Stderr, "e2e:", err)
			return 1
		}
		if stack.project != e2eProject {
			_ = compose("down", "-v", "--remove-orphans")
		}
		// Teardown is registered before `up`, so a half-started stack is
		// removed too. `down -v` only touches this project's volume.
		if os.Getenv("PAYFLOW_E2E_KEEP_STACK") != "1" {
			defer func() { _ = compose("down", "-v", "--remove-orphans") }()
		}
		if err := compose("up", "--build", "-d"); err != nil {
			fmt.Fprintln(os.Stderr, "e2e: docker compose up:", err)
			return 1
		}
	}
	if err := waitReady(readyTimeout); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: stack not ready:", err)
		_ = compose("logs", "--no-color", "--tail", "50")
		return 1
	}

	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: grpc client:", err)
		return 1
	}
	defer conn.Close()
	stack.client = payflowv1.NewPaymentServiceClient(conn)

	pool, err := pgxpool.New(context.Background(), dbURL)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e: db pool:", err)
		return 1
	}
	defer pool.Close()
	stack.pool = pool

	code := m.Run()
	if n, err := processingLeftBehind(); err != nil || n != 0 {
		fmt.Fprintf(os.Stderr, "e2e: KPI check failed: %d payment(s) created by the suite still processing (err %v)\n", n, err)
		code = 1
	} else {
		fmt.Fprintln(os.Stderr, "e2e: KPI check: 0 payments left processing")
	}
	return code
}

// portsFree fails when any published port already answers: the demo stack
// (or anything else) holds it, and `up` would fail or hit the wrong stack.
func portsFree() error {
	for _, addr := range publishedPorts {
		d := net.Dialer{Timeout: 300 * time.Millisecond}
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		conn, err := d.DialContext(ctx, "tcp", addr)
		cancel()
		if err == nil {
			_ = conn.Close()
			return fmt.Errorf("%s is already in use by another stack; stop the demo stack with `docker compose stop` (keeps its data), "+
				"remove a leftover e2e stack with `docker compose -p "+e2eProject+" down -v`, "+
				"or run against a running stack with PAYFLOW_E2E_REUSE_STACK=1", addr)
		}
	}
	return nil
}

// compose runs `docker compose` against the suite's project and files.
func compose(args ...string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Minute)
	defer cancel()
	_, err := composeOutput(ctx, os.Stderr, args...)
	return err
}

// composeOutput runs `docker compose` bounded by ctx and returns its stdout.
func composeOutput(ctx context.Context, stderr io.Writer, args ...string) ([]byte, error) {
	full := []string{"compose", "--project-directory", stack.root}
	if stack.project != "" {
		full = append(full, "-p", stack.project)
	}
	for _, f := range stack.files {
		full = append(full, "-f", f)
	}
	full = append(full, args...)
	cmd := exec.CommandContext(ctx, "docker", full...) //nolint:gosec // fixed binary; args come from this file and env
	// Cancelling kills docker only; a compose plugin child still holding the
	// output pipe must not keep Wait blocked past ctx.
	cmd.WaitDelay = 5 * time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = stderr
	err := cmd.Run()
	if stderr == os.Stderr && out.Len() > 0 && args[0] != "logs" && args[0] != "ps" {
		_, _ = os.Stderr.Write(out.Bytes())
	}
	return out.Bytes(), err
}

// waitReady blocks until every readiness condition of SAD §7 holds, or
// reports the one that was still failing at the deadline.
func waitReady(timeout time.Duration) error {
	checks := []struct {
		name string
		fn   func(context.Context) error
	}{
		{"migrate and seed jobs completed", oneShotJobsDone},
		{"api gRPC health SERVING", grpcServing},
		{"api /healthz 200", httpOK(apiURL + "/healthz")},
		{"mockprovider /healthz 200", httpOK(mockURL + "/healthz")},
		{"worker logged worker ready", workerReady},
	}
	deadline := time.Now().Add(timeout)
	for _, c := range checks {
		for {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			err := c.fn(ctx)
			cancel()
			if err == nil {
				break
			}
			if time.Now().After(deadline) {
				return fmt.Errorf("%s: %w", c.name, err)
			}
			time.Sleep(500 * time.Millisecond)
		}
	}
	return nil
}

func oneShotJobsDone(ctx context.Context) error {
	out, err := composeOutput(ctx, nil, "ps", "-a", "--format", "json", "migrate", "seed")
	if err != nil {
		return err
	}
	type psRow struct {
		Service  string
		State    string
		ExitCode int
	}
	var rows []psRow
	trimmed := bytes.TrimSpace(out)
	if bytes.HasPrefix(trimmed, []byte("[")) {
		_ = json.Unmarshal(trimmed, &rows)
	} else {
		sc := bufio.NewScanner(bytes.NewReader(trimmed))
		for sc.Scan() {
			var r psRow
			if json.Unmarshal(sc.Bytes(), &r) == nil {
				rows = append(rows, r)
			}
		}
	}
	done := map[string]bool{}
	for _, r := range rows {
		if r.State == "exited" && r.ExitCode != 0 {
			return fmt.Errorf("%s exited with code %d", r.Service, r.ExitCode)
		}
		done[r.Service] = r.State == "exited"
	}
	if !done["migrate"] || !done["seed"] {
		return fmt.Errorf("not yet: %+v", rows)
	}
	return nil
}

func grpcServing(ctx context.Context) error {
	conn, err := grpc.NewClient(grpcAddr, grpc.WithTransportCredentials(insecure.NewCredentials()))
	if err != nil {
		return err
	}
	defer conn.Close()
	resp, err := healthpb.NewHealthClient(conn).Check(ctx, &healthpb.HealthCheckRequest{Service: payflowv1.PaymentService_ServiceDesc.ServiceName})
	if err != nil {
		return err
	}
	if resp.GetStatus() != healthpb.HealthCheckResponse_SERVING {
		return fmt.Errorf("status %v", resp.GetStatus())
	}
	return nil
}

func httpOK(url string) func(context.Context) error {
	return func(ctx context.Context) error {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return err
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return fmt.Errorf("status %d", resp.StatusCode)
		}
		return nil
	}
}

func workerReady(ctx context.Context) error {
	out, err := composeOutput(ctx, nil, "logs", "--no-color", "--no-log-prefix", "worker")
	if err != nil {
		return err
	}
	if !bytes.Contains(out, []byte(`"msg":"worker ready"`)) {
		return errors.New("no worker ready log entry yet")
	}
	return nil
}

func processingLeftBehind() (int, error) {
	stack.mu.Lock()
	ids := append([]string(nil), stack.created...)
	stack.mu.Unlock()
	if len(ids) == 0 {
		return 0, nil
	}
	var n int
	err := stack.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM payments
		 WHERE id = ANY($1::uuid[]) AND status = 'processing' AND order_id NOT LIKE $2`,
		ids, keepProcessingPrefix+"%").Scan(&n)
	return n, err
}

// ---- scenario helpers ----

type scenario struct{ t *testing.T }

// newScenario resets the mock to its default mode before and after the test.
func newScenario(t *testing.T) *scenario {
	t.Helper()
	s := &scenario{t: t}
	s.setMode("notify")
	t.Cleanup(func() { s.setMode("notify") })
	return s
}

func asMerchant(id uuid.UUID) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "x-payflow-merchant-id", id.String())
}

func uniqueOrderID(prefix string) string { return prefix + uuid.NewString() }

// create creates a payment and returns the answer and the ack time.
func (s *scenario) create(merchant uuid.UUID, amount int64, currency, orderID string) (*payflowv1.CreatePaymentResponse, time.Time) {
	s.t.Helper()
	resp, err := stack.client.CreatePayment(asMerchant(merchant),
		&payflowv1.CreatePaymentRequest{Amount: amount, Currency: currency, OrderId: orderID})
	ack := time.Now()
	if err != nil {
		s.t.Fatalf("CreatePayment: %v", err)
	}
	stack.mu.Lock()
	stack.created = append(stack.created, resp.GetPayment().GetId())
	stack.mu.Unlock()
	return resp, ack
}

func (s *scenario) get(merchant uuid.UUID, id string) *payflowv1.Payment {
	s.t.Helper()
	resp, err := stack.client.GetPayment(asMerchant(merchant), &payflowv1.GetPaymentRequest{PaymentId: id})
	if err != nil {
		s.t.Fatalf("GetPayment(%s): %v", id, err)
	}
	return resp.GetPayment()
}

// waitFinal polls GetPayment every 50 ms until the status leaves PROCESSING.
func (s *scenario) waitFinal(merchant uuid.UUID, id string, within time.Duration) (*payflowv1.Payment, time.Time) {
	s.t.Helper()
	deadline := time.Now().Add(within)
	for {
		p := s.get(merchant, id)
		if p.GetStatus() != payflowv1.PaymentStatus_PAYMENT_STATUS_PROCESSING {
			return p, time.Now()
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("payment %s still PROCESSING after %v", id, within)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

type mockAttempt struct {
	ArrivedAt time.Time `json:"arrived_at"`
	Mode      string    `json:"mode"`
}

type mockRecord struct {
	PaymentID          string        `json:"payment_id"`
	ChargeCount        int           `json:"charge_count"`
	ProviderReference  *string       `json:"provider_reference"`
	Attempts           []mockAttempt `json:"attempts"`
	NotificationSentAt *time.Time    `json:"notification_sent_at"`
}

func (s *scenario) mockRecord(paymentID string) mockRecord {
	s.t.Helper()
	var rec mockRecord
	s.doJSON(http.MethodGet, mockURL+"/control/payments/"+paymentID, "", http.StatusOK, &rec)
	return rec
}

func (s *scenario) setMode(mode string) {
	s.t.Helper()
	s.doJSON(http.MethodPut, mockURL+"/control/mode", `{"mode":"`+mode+`"}`, http.StatusNoContent, nil)
}

// doJSON sends a request; wantCode 0 accepts any status. It returns the status.
func (s *scenario) doJSON(method, url, body string, wantCode int, out any) int {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, url, strings.NewReader(body))
	if err != nil {
		s.t.Fatal(err)
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		s.t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	if wantCode != 0 && resp.StatusCode != wantCode {
		s.t.Fatalf("%s %s = %d, want %d", method, url, resp.StatusCode, wantCode)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			s.t.Fatalf("decode %s: %v", url, err)
		}
	}
	return resp.StatusCode
}
