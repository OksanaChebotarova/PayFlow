# Epic — walking-payment-path

> **Spec:** [spec.md](../spec.md) · **Design:** [sad.md](../sad.md) · **Data model:** [data-model.md](../data-model.md) · **API:** [openapi.yaml](../contracts/openapi.yaml), [provider.openapi.yaml](../contracts/provider.openapi.yaml), [payment_service.proto](../contracts/payflow/v1/payment_service.proto) · **ADRs:** [adr/](../adr/)

## Goal

A payment travels from a merchant's `CreatePayment` through PostgreSQL, the worker, the (mock) Provider and its notification back to a final status readable with `GetPayment`, with no manual step, proven by an automated end-to-end check (spec §2). The step also closes its three rules for good, each with its own check: an outage never loses a payment, an irrelevant notification never changes one, a repeated charge request never charges twice.

## Scope

- **In:** schema (merchants, payments, jobs) + merchant seed fixture; `internal/payment`, `internal/merchant`, `internal/webhook`, `internal/provider`, `internal/worker`; gRPC `PaymentService` (create, get, merchant interceptor); HTTP provider-notification intake; mock provider charges / modes / control / notifier; wiring of the three binaries; loopback-only compose stack; `test/e2e/` with `make test-e2e`. Surfaces: `backend-service`, `worker` (no `ui` layer).
- **Out (spec §3):** real merchant authentication (step 3); idempotent creation and duplicate-order guard (steps 4–5); notification hardening — signatures, event dedupe, stale ordering, refusing malformed bodies (step 6); declined/failed/timeout provider scenarios, status checks, `unknown` (step 7); crash-safe claim, lease, capped back-off (step 8); listing or searching payments.

## Task map

Same DAG as [tasks.json](../tasks.json). Waves run left to right; tasks in one wave can run in parallel unless they share a lane.

```mermaid
flowchart LR
    T1["T1 migration: schema"] --> T2["T2 infra: seed + testutil"]
    T3["T3 domain: payment rules"] --> T4["T4 app: create + get"]
    T2 --> T4
    T2 --> T6["T6 ports: proto + interceptor"]
    T2 --> T12["T12 infra: jobs SQL"]
    T4 --> T5["T5 infra: outcome + acceptance writes"]
    T4 --> T7["T7 ports: CreatePayment"]
    T4 --> T8["T8 ports: GetPayment"]
    T6 --> T7
    T6 --> T8
    T5 --> T9["T9 app: webhook service"]
    T5 --> T13["T13 app: worker loop"]
    T9 --> T10["T10 ports: notification route"]
    T11["T11 infra: provider client"] --> T13
    T12 --> T13
    T14["T14 tests: mock charges + control"] --> T15["T15 wiring: mock notifier"]
    T7 --> T16["T16 wiring: api + worker"]
    T8 --> T16
    T10 --> T16
    T13 --> T16
    T15 --> T17["T17 wiring: compose stack"]
    T16 --> T17
    T2 --> T17
    T17 --> T18["T18 tests: e2e harness + walking path"]
    T18 --> T19["T19 tests: e2e outage + charge-once"]
    T18 --> T20["T20 tests: e2e notification rules + latency"]
```

**Waves:** 1 — T1, T3, T11, T14 · 2 — T2, T15 · 3 — T4, T6, T12 · 4 — T5, T7, T8 · 5 — T9, T13 · 6 — T10 · 7 — T16 · 8 — T17 · 9 — T18 · 10 — T19, T20.

**Lanes (serialized despite the wave):** `internal/payment/{service,repository}.go` — T4 → T5 · `internal/grpcapi/server.go` + `errors.go` — T6 → T7 → T8 (T6 folds the proto change in: compile-coupled with the handlers) · `internal/config/config.go` — T15, T16 · `internal/worker/` — T12 → T13 · `internal/mockprovider/` — T14 → T15 · `layer: migration` — T1.

## Tasks

See [tracker.md](./tracker.md) for status. Machine contract: [tasks.json](../tasks.json).

| # | Task | Layer | Blocked by | DoD (short) |
|---|---|---|---|---|
| T1 | [Promote the staged merchants, payments and jobs migrations](./create-schema-tables.md) | migration | — | migrations apply and revert cleanly; constraint test green |
| T2 | [Seed fixture and testutil helpers](./seed-fixture-and-testutil.md) | infra | T1 | every integration DB has both merchants; builders work |
| T3 | [Payment domain types, statuses and validation](./payment-domain-validation.md) | domain | — | every violation returned at once; unit tests green |
| T4 | [Payment Create (one tx) and merchant-scoped Get](./payment-create-and-get.md) | app | T2, T3 | one pending charge job per payment; AC-15 rollback; foreign = missing |
| T5 | [Conditional outcome update and set-if-empty reference](./payment-outcome-and-acceptance.md) | infra | T4 | QG-1 concurrency tests green |
| T6 | [Proto promotion, merchant lookup and interceptor](./merchant-contract-and-interceptor.md) | ports | T2 | `gen/` matches; unknown merchant refused before any handler |
| T7 | [CreatePayment RPC](./create-payment-rpc.md) | ports | T4, T6 | INVALID_PAYMENT + BadRequest, TRY_AGAIN mapped |
| T8 | [GetPayment RPC](./get-payment-rpc.md) | ports | T4, T6 | three not-found answers byte-identical (QG-5) |
| T9 | [Webhook notification service](./webhook-notification-service.md) | app | T5 | applied / three ignored reasons logged |
| T10 | [POST /v1/provider-notifications](./provider-notification-route.md) | ports | T9 | 204 recorded-or-ignored, 503 not recorded |
| T11 | [Provider HTTP client](./provider-http-client.md) | infra | — | every answer classified per SAD §6 table |
| T12 | [Worker jobs SQL](./worker-job-queue-sql.md) | infra | T2 | SKIP LOCKED claim; DB-clock reschedule; closed states |
| T13 | [Worker delivery loop](./worker-delivery-loop.md) | app | T5, T11, T12 | skip / retry / refuse / accept branches green |
| T14 | [Mock charges, modes and control routes](./mock-provider-charges-and-control.md) | tests | — | charge_count ≤ 1 per id in every mode |
| T15 | [Mock notifier and mockprovider wiring](./mock-provider-notifier.md) | wiring | T14 | one notification within 1 s in `notify` mode |
| T16 | [api and worker wiring](./api-and-worker-wiring.md) | wiring | T7, T8, T10, T13 | binaries build; worker config validated |
| T17 | [Loopback-only compose stack with seed job](./compose-local-only-stack.md) | wiring | T2, T15, T16 | `docker compose up` reaches SUCCEEDED |
| T18 | [E2E harness, make test-e2e, walking path](./e2e-harness-and-walking-path.md) | tests | T17 | ≤ 1 s / ≤ 1 s / ≤ 5 s timing; KPI 0 left processing |
| T19 | [E2E outage and charge-once](./e2e-outage-and-charge-once.md) | tests | T18 | three outage modes + charge-once green |
| T20 | [E2E notification rules and latency](./e2e-notification-rules-and-latency.md) | tests | T18 | AC-11/12/16/17 + p95 thresholds green |

## Risks / Hard rules

- **Invariants live in PostgreSQL** (CHECK / UNIQUE / FK), never only in Go; no triggers, no stored procedures — `CLAUDE.md §Persistence`, repo ADR-0003.
- **Only the payment repository writes `status` (guarded by `processing`) and `provider_reference` (set if empty)** — SAD §8, ADR-0005, R4.
- **Every merchant-facing query is scoped by the merchant id from the request context**; foreign, missing and malformed ids answer identically — SAD §8, AC-06/AC-08.
- **Error translation happens only in `internal/grpcapi`**; reasons `MERCHANT_UNKNOWN`, `INVALID_PAYMENT`, `PAYMENT_NOT_FOUND`, `TRY_AGAIN` are contract — SAD §8.
- **The mock stays outside PayFlow**: HTTP contract only, in-memory state, outages via modes not restarts — ADR-0001, ADR-0007, R11.
- **Local-only**: every compose port bound to `127.0.0.1` while the merchant id is not a secret and notifications are unsigned — SAD §2, R1, R2.
- **No retry cap, fixed 2 s delay from the DB clock** — deliberately step 8's to change (ADR-0004, R8).
- **Breakdown decision for R5:** e2e tests get their own `e2e` build tag, `make test-e2e` and CI job (T18).
