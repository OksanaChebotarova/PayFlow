# PayFlow — working conventions

Payment-orchestration service in Go 1.26 + PostgreSQL. The source of truth for
architecture is [`docs/architecture-map.md`](docs/architecture-map.md) and the
ADRs in [`docs/adr/`](docs/adr/); this file restates the rules every change
must follow. If the two ever disagree, the map wins — fix this file.

## Commands

| Task | Command |
|---|---|
| Build | `make build` (`go build ./...`) |
| Unit tests (no Docker) | `make test` (`go test ./...`) |
| Integration tests (Docker) | `make test-integration` (`go test -tags=integration -count=1 ./...`) |
| End-to-end tests (Docker Compose) | `make test-e2e` (`go test -tags=e2e -count=1 -p 1 -timeout 20m ./test/e2e/...`; recreates the stack under its own compose project `payflow-e2e`, refuses to run while the demo stack holds the ports); `make test-e2e-latency` for the p95 scenario |
| Lint | `make lint` (golangci-lint, config `.golangci.yml`) |
| Regenerate gRPC code | `make generate` (buf; commit the `gen/` diff) |
| Migrations | `make migrate-up` / `make migrate-down` (goose, `PAYFLOW_DATABASE_URL`) |
| Local stack | `docker compose up --build` — api gRPC :9090, HTTP :8080, mockprovider :8081 |

Tool versions are pinned in the `Makefile`; CI runs the same targets.

## Layout (package by domain — ADR-0002)

- `cmd/api`, `cmd/worker`, `cmd/mockprovider` — the three binaries. All wiring
  is explicit constructor injection in `main.go`; no DI framework, no
  package-level globals.
- `internal/<domain>/` (`payment`, `merchant`, `webhook`, `provider`, `worker`,
  `mockprovider`) — inside a domain, files split by role: `<domain>.go` (types
  and rules), `service.go`, `repository.go` (SQL). Interfaces are declared by
  the consumer, kept small.
- `internal/grpcapi/` — merchant gRPC transport; `internal/httpapi/` — chi
  router for webhooks and `/healthz`.
- `internal/config/` — `PAYFLOW_*` env vars → validated config, fail fast.
- `internal/platform/postgres/` — pool, `WithTx`, SQLSTATE mapping.
- `api/proto/payflow/v1/` — the `.proto` contract; `gen/` — buf output,
  committed, **never edited by hand**.
- Binaries talk to each other only through PostgreSQL (jobs table) and HTTP
  (provider calls, webhooks); packages call each other directly.

## Errors (ADR-0004)

- Domain packages export sentinel errors (`var ErrNotFound = errors.New(...)`)
  and wrap with `fmt.Errorf("...: %w", err)`.
- Only `internal/grpcapi` translates them, via `errors.Is`, into gRPC status
  codes plus `google.rpc.ErrorInfo` with a stable `reason` (e.g. `NOT_FOUND`,
  `ALREADY_EXISTS` + `IDEMPOTENCY_KEY_REUSED`).
- The HTTP webhook endpoint answers with plain status codes.

## Persistence (ADR-0003)

- `pgx/v5` with hand-written SQL in each domain's `repository.go`.
- Every merchant-facing query is scoped by `merchant_id`.
- Multi-statement work goes through `postgres.WithTx`.
- Invariants are DB constraints (CHECK, unique / partial unique indexes, FK),
  never only Go checks. Map violations with `postgres.IsUniqueViolation` /
  `IsCheckViolation` to the domain's sentinel errors. No stored procedures.
- IDs are UUIDv7 generated in Go (`uuid.NewV7()`), stored as `uuid`.

## Migrations (ADR-0003)

- goose SQL files in `migrations/`, timestamped versions:
  `goose -dir migrations create <name> sql`.
- Each file has `-- +goose Up` and `-- +goose Down`; the down must revert the up.
- Migrations are embedded (`migrations.FS`) and applied by `internal/testutil`
  for every integration test.

## Tests — test first

- Red → green → refactor: write the failing test before the code.
- Unit tests sit next to the code (`*_test.go`), table-driven, no Docker.
- Tests that need PostgreSQL start with `//go:build integration` and use
  `testutil.NewPostgres(t)` (Testcontainers, migrated database).
- End-to-end scenarios live in `test/e2e/`, carry `//go:build e2e` and run
  against the compose stack via `make test-e2e` (feature ADR-0008); `make
  test-integration` never builds images.

## Config and logging

- Env vars with the `PAYFLOW_` prefix, validated at start-up.
- `log/slog` JSON logs; carry `payment_id` / `job_id` / `merchant_id` fields
  where known.
