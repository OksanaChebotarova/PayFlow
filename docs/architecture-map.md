---
status: current
mode: greenfield-bootstrap
updated_at: "2026-11-12"
reflects_commit: "824ed15"
language: "go 1.26"
build_cmd: "go build ./..."
test_cmd: "go test ./..."
lint_cmd: "golangci-lint run"
migration_tool: "goose"
frontend: ""
---

# Architecture map — PayFlow

> The **current** architecture (what exists today), produced by `survey` and read by
> specify / design / data-model / implement. Refresh with `survey` when the repo drifts past
> `reflects_commit`. This is generated; a hand-maintained `docs/architecture.md`, if present, is
> authoritative and reconciled below — not replaced.

**Mode: greenfield-bootstrap.** Nothing is built yet. Everything below is the **decided foundation** — the target baseline that `/sdd:scaffold` materializes and every feature then follows. Paths are targets until the scaffold lands; citations point at the ADR that fixed each choice.

## Stack

- Language / runtime: Go 1.26 (installed toolchain `go1.26.5`) — [ADR-0001](./adr/0001-build-on-go-and-postgresql.md)
- Merchant API: gRPC (`google.golang.org/grpc`), contract in `.proto` under `api/proto/payflow/v1/`, code generated with `buf` — [ADR-0004](./adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md)
- Webhook intake + health: HTTP via `chi` — [ADR-0004](./adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md)
- Datastore: PostgreSQL, accessed with `pgx/v5` + `pgxpool`, hand-written SQL — [ADR-0003](./adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
- Migrations: `goose`, SQL files with timestamped versions — [ADR-0003](./adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
- Config / logging: environment variables parsed in `internal/config`, `log/slog` JSON handler — standard library only
- Tests: `go test`; integration tests behind the `integration` build tag, real PostgreSQL via Testcontainers
- Build / test / lint:
  - build — `go build ./...`
  - unit tests — `go test ./...` (no Docker needed)
  - integration tests — `go test -tags=integration ./...` (needs Docker)
  - lint — `golangci-lint run` (config `.golangci.yml`)
  - codegen — `buf generate` (CI fails if generated code differs from the committed copy)
  - all wrapped by `Makefile` targets `build`, `test`, `test-integration`, `lint`, `generate`, `migrate-up`, `migrate-down`
- CI: GitHub Actions, one workflow running generate-check + build + lint + unit + integration tests

## C4 — system as it is

Target baseline (to be scaffolded), not yet running code.

```mermaid
C4Container
    title PayFlow — target containers
    Person(merchant, "Merchant", "Simulated client that creates payments and reads their status")
    System_Ext(provider, "Payment provider", "Played by the mock provider in tests and demo")
    Container(api, "api", "Go, gRPC + chi", "Merchant gRPC API and provider webhook intake")
    Container(worker, "worker", "Go", "Claims jobs, calls the provider, runs status checks")
    Container(mock, "mockprovider", "Go, HTTP", "Fake provider: behaviour modes switched through /control")
    ContainerDb(db, "PostgreSQL", "PostgreSQL", "Merchants, payments, jobs, processed webhook events")
    Rel(merchant, api, "Creates and reads payments", "gRPC")
    Rel(api, db, "Writes payment and job in one transaction", "pgx")
    Rel(worker, db, "Claims jobs with a lease and updates status", "pgx")
    Rel(worker, provider, "Charges and checks status", "HTTP")
    Rel(provider, api, "Sends webhooks (signed from roadmap step 6)", "HTTP")
    Rel(mock, api, "Sends webhooks in tests and demo (signed from roadmap step 6)", "HTTP")
```

## Module inventory

Package-by-domain layout — [ADR-0002](./adr/0002-organize-code-by-domain-with-three-binaries.md). Inside a domain package files split by role (`<domain>.go` types and rules, `service.go`, `repository.go` with SQL); interfaces are declared by the consumer. All paths are `(new)`.

| Module | Path | Layers | Wired at | Responsibility |
|---|---|---|---|---|
| api binary | `cmd/api/` | entry point | `cmd/api/main.go` (new) | Reads config, opens the pool, starts gRPC + HTTP servers, graceful shutdown |
| worker binary | `cmd/worker/` | entry point | `cmd/worker/main.go` (new) | Reads config, runs the worker pool until signalled |
| mockprovider binary | `cmd/mockprovider/` | entry point | `cmd/mockprovider/main.go` (new) | Runs the fake provider HTTP server |
| proto contract | `api/proto/payflow/v1/` | contract | `buf.gen.yaml` (new) | Merchant API definition (`.proto`) |
| generated code | `gen/payflow/v1/` | generated | `buf.gen.yaml` (new) | `buf generate` output, committed, never edited by hand |
| config | `internal/config/` | infra | `cmd/*/main.go` (new) | Env vars → validated `Config` struct |
| postgres platform | `internal/platform/postgres/` | infra | `cmd/*/main.go` (new) | Pool setup, transaction helper, error mapping (unique violation → domain error) |
| grpcapi | `internal/grpcapi/` | transport | `cmd/api/main.go` (new) | gRPC server, auth + error interceptors, maps domain errors to status codes |
| httpapi | `internal/httpapi/` | transport | `cmd/api/main.go` (new) | chi router: webhook endpoint, health |
| payment | `internal/payment/` | domain + service + repository | `internal/grpcapi` (new) | Payment entity, state machine, create / get, conditional status transitions |
| merchant | `internal/merchant/` | domain + service + repository | `internal/grpcapi` (new) | Merchants, hashed API keys, lookup by key |
| webhook | `internal/webhook/` | service + repository | `internal/httpapi` (new) | Applies provider notifications to payments; signature check and processed `event_id` dedupe arrive with roadmap step 6 |
| provider | `internal/provider/` | client | `internal/worker` (new) | Provider interface + HTTP client used by the worker |
| worker | `internal/worker/` | runtime | `cmd/worker/main.go` (new) | Job claiming, leases, retries with back-off, status checks |
| mockprovider | `internal/mockprovider/` | fake service | `cmd/mockprovider/main.go` (new) | Behaviour modes `notify` / `silent` / `unavailable` / `drop` / `hang`, switched through `/control` (walking-payment-path ADR-0007); later steps add decline and late-notification scenarios |
| test helpers | `internal/testutil/` | test | integration tests (new) | Testcontainers PostgreSQL, applies migrations |
| e2e tests | `test/e2e/` | test | `make test-e2e` (`//go:build e2e`) | Full-path and headline failure scenarios against the docker compose stack (all three binaries) |
| migrations | `migrations/` | schema | `goose` (new) | Timestamped SQL migrations |

## Conventions (cited — the rules a new feature must match)

- **Module wiring / registration:** explicit constructor injection in `cmd/<binary>/main.go`, no DI framework, no package-level globals — [ADR-0002](./adr/0002-organize-code-by-domain-with-three-binaries.md)
- **Error handling:** domain packages export sentinel errors (`var ErrNotFound = errors.New(...)`) and wrap with `fmt.Errorf("...: %w", err)`; only `internal/grpcapi` translates them, via `errors.Is`, to gRPC status codes + `google.rpc.ErrorInfo` with a stable `reason` (e.g. `NOT_FOUND`, `ALREADY_EXISTS` + `IDEMPOTENCY_KEY_REUSED`). The HTTP webhook endpoint answers with plain status codes — [ADR-0004](./adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md)
- **IDs:** UUIDv7 generated in Go (`uuid.NewV7()`), stored as `uuid` — [ADR-0003](./adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
- **Persistence / DB access:** `pgx/v5` with hand-written SQL in each domain's `repository.go`; every merchant-facing query is scoped by `merchant_id`; multi-statement work goes through the transaction helper in `internal/platform/postgres`; invariants are DB constraints (CHECK, unique / partial unique indexes, FK), never only Go checks; no stored procedures — [ADR-0003](./adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
- **Migrations:** `goose` SQL files in `migrations/`, timestamped versions (`goose create <name> sql`), each with `-- +goose Up` and `-- +goose Down` — [ADR-0003](./adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
- **Tests:** test first (red → green, `tdd: true`). Unit tests sit next to the code (`*_test.go`), table-driven, no Docker. Tests that need PostgreSQL start with `//go:build integration` and use `internal/testutil`. End-to-end scenarios live in `test/e2e/`, carry `//go:build e2e` and run against the docker compose stack with `make test-e2e` (feature ADR-0008), so `make test-integration` never builds images.
- **Config / logging:** env vars with the `PAYFLOW_` prefix, validated at start-up (fail fast); `slog` JSON logs carrying `payment_id` / `job_id` / `merchant_id` fields where known.
- **Inter-module communication:** direct Go calls between packages through small consumer-declared interfaces; between binaries only through PostgreSQL (jobs table) and HTTP (provider calls, webhooks) — [ADR-0002](./adr/0002-organize-code-by-domain-with-three-binaries.md)
- **Generated code:** `buf generate` writes to `gen/`; generated files are committed and never edited by hand.
- **UI / styling:** N/A — no frontend.

## Datastores

| Store | Engine | Accessed via | Notes |
|---|---|---|---|
| main database | PostgreSQL (version pinned in `docker-compose.yml` at scaffold time) | `pgx/v5` pool in `internal/platform/postgres` | Single store for merchants, payments, jobs (queue via `FOR UPDATE SKIP LOCKED` / lease) and processed webhook events |

## Frontend / UI foundation

<!-- N/A: no frontend -->

## Where things live / closest precedents

- A new merchant-facing operation → an RPC in `api/proto/payflow/v1/`, its handler in `internal/grpcapi/`, logic in the owning domain package. No precedent yet; the first one is the create-payment RPC from roadmap step 2.
- A new rule about payment state → `internal/payment/` (state machine) plus a DB constraint in a migration.
- A new background behaviour → `internal/worker/`, driven by a row in the jobs table.
- A new provider failure mode → a scenario in `internal/mockprovider/` plus the test that uses it.

## Constraints & known tech-debt

- **Docker is required for integration tests and the demo.** Unit tests run without it; CI has Docker regardless.
- **Tools are pinned in the `Makefile`** (buf, protoc-gen-go, protoc-gen-go-grpc, golangci-lint, goose) and run via `go run pkg@version` — only the Go toolchain and GNU make are needed. buf v1.75 needs Go ≥ 1.26.7, so `make generate` auto-switches the toolchain (`GOTOOLCHAIN=auto`). On Windows, `make` comes from `winget install ezwinports.make`.
- **PostgreSQL image is `postgres:17.6-alpine`**, pinned in `docker-compose.yml` and `internal/testutil.PostgresImage` — change both together.
- **Roadmap wording predates the gRPC choice:** `docs/roadmap.md` and `docs/spikes.md` still say `POST /payments` and "HTTP auth middleware". Re-run `/sdd:roadmap` after this map so the zones point at `internal/grpcapi/` and the real packages.
- **AI reviewer in CI is deferred** — a Claude GitHub Action on pull requests was discussed and postponed until after the scaffold; it needs an `ANTHROPIC_API_KEY` repository secret added by the owner.

## Reconciliation with the authored architecture doc

No authored architecture doc; this map is the current reference. Earlier decisions in `docs/spikes.md` (Go, chi, PostgreSQL, goose, GitHub Actions, Testcontainers, `FOR UPDATE SKIP LOCKED`, lease) are kept. One change: the merchant API moves from chi/REST to gRPC — chi now serves only webhooks and health ([ADR-0004](./adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md)).
