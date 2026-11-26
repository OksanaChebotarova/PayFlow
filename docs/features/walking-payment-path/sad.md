---
status: Draft
owner: "Ksym Owly"
reviewers: ["Tech Lead", "Security Lead"]
updated_at: "2026-11-22"
feature_size: "M"
target_surfaces: [backend-service, worker]  # filled in §4 — subset of: backend-service | web-frontend | mobile-app | desktop-app | cli | worker | library-sdk. Read (never re-derived) by api/sequences/tasks/plan-tests/review → _shared/surfaces.md
---

# Software Architecture Document — walking-payment-path

<!-- 12 Arc42 sections. Empty section → <!-- N/A: <one-line reason> -->. -->
<!-- C4 Context (L1) lives inline in §3. C4 Container (L2) lives inline in §5. -->
<!-- Numbers in §10 come VERBATIM from spec.md §6 NFR — no inventing, no rounding. -->

## 1. Introduction and goals

**Intent.** The walking payment path makes a payment travel from a Merchant's create request to a final status through every part of PayFlow (api → PostgreSQL → worker → Provider → provider notification → api) with no manual step, proven by an automated end-to-end check. It fixes the contract roadmap steps 3–8 build on: the input fields and their validation, the five payment statuses, the shape of a payment read and merchant scoping. It also fixes three rules, each with its own check: a provider outage never loses a payment, an irrelevant provider notification never changes one, and a repeated charge request never charges twice. The step serves the Merchant (create a payment, learn its outcome), the Owner (a thin, always-runnable path to hang each next invariant on) and the Interviewer (a green check proving the path exists).

**Top-3 quality goals (1-liners; full scenarios in §10):**

1. **Status integrity** — the first final outcome recorded wins and a final status never changes (0 final-status regressions).
2. **Charge-once under retries** — however many times a charge request is delivered, the Provider takes the money at most once per payment, and a provider outage only delays a payment, never loses it.
3. **End-to-end timeliness** — create → succeeded within 5 s of the create acknowledgement, on every CI run.

**Stakeholders.**

| Role | Interest | Sign-off owner? |
|---|---|---|
| Merchant | Creates payments and reads their status; must never see another merchant's payment | No |
| Provider | Receives charge requests, reports charge outcomes as provider notifications; played by the mock provider | No |
| Owner (Ksym Owly) — stakeholder, not a system actor | A thin path that roadmap steps 3–8 extend without reopening this step (reopen-count KPI) | No |
| Interviewer — stakeholder, not a system actor | A green end-to-end check that proves the path exists | No |
| Security Lead | Reviews the merchant authorization boundary and the knowingly unauthenticated notification intake (spec §6.1: security review required) | Yes |
| Tech Lead | SAD approval | Yes |

<!-- Decision overrides (¶4) — populated by the critic resolution loop, empty otherwise. -->

## 2. Constraints

**Technical.**
- Go 1.26 (installed toolchain `go1.26.5`; `make generate` switches to ≥ 1.26.7 for buf via `GOTOOLCHAIN=auto`) — repo [ADR-0001](../../adr/0001-build-on-go-and-postgresql.md).
- PostgreSQL 17.6 (`postgres:17.6-alpine`, pinned in `docker-compose.yml` and `internal/testutil.PostgresImage` — change both together), accessed with `pgx/v5` + `pgxpool`, hand-written SQL per domain `repository.go`; goose SQL migrations with timestamped versions, embedded via `migrations.FS` — repo [ADR-0003](../../adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md).
- Merchant API over gRPC (`google.golang.org/grpc`, contract in `api/proto/payflow/v1/`, `buf generate` into committed `gen/`); provider notification intake and `/healthz` over HTTP via `chi` — repo [ADR-0004](../../adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md).
- Package-by-domain with three binaries (`cmd/api`, `cmd/worker`, `cmd/mockprovider`); binaries talk to each other only through PostgreSQL and HTTP; wiring is explicit constructor injection in `main.go` — repo [ADR-0002](../../adr/0002-organize-code-by-domain-with-three-binaries.md).
- Invariants are DB constraints (CHECK, unique / partial unique indexes, FK), never only Go checks; no stored procedures — repo ADR-0003. A rule that compares a row's old and new values (a final status never changes) cannot be a CHECK; §4 decides how it is enforced.
- Integration and end-to-end tests need Docker (Testcontainers); unit tests do not.

**Organisational.**
- One developer (the Owner), part-time; no external deadline. Effort budget: the roadmap sizes this step M.
- A green step is never reopened; build order is walking skeleton first, then one invariant + its test per roadmap step (`docs/idea-brief.md` §6, `docs/roadmap.md`).
- **Local-only until roadmap steps 3 and 6 (hard).** The stack runs only on the developer's machine and in CI. This is the condition under which the spec's accepted security debt (non-secret merchant identifier, unsigned provider notifications) is tolerable, so this step enforces it in configuration: it changes `docker-compose.yml` so that every published port is bound to `127.0.0.1` (today the ports are published on all interfaces; see §7).

**Conventions.**
- [`CLAUDE.md`](../../../CLAUDE.md) and the Conventions section of [`docs/architecture-map.md`](../../architecture-map.md).
- Domain sentinel errors wrapped with `%w`, translated to gRPC status + `google.rpc.ErrorInfo` only in `internal/grpcapi`; the HTTP notification endpoint answers with plain status codes.
- IDs are UUIDv7 generated in Go, stored as `uuid`; every merchant-facing query is scoped by `merchant_id`; multi-statement work goes through `postgres.WithTx`.
- `PAYFLOW_*` env vars validated at start-up (fail fast); `log/slog` JSON with `payment_id` / `job_id` / `merchant_id` where known.
- Test first; unit tests table-driven next to the code; PostgreSQL tests behind `//go:build integration`; end-to-end scenarios in `test/e2e/`.

**Regulatory / external.**
- No cardholder data and no personal data: money never passes through PayFlow, no payer data is collected, merchants must not put personal data in the order id (spec §6.1). PCI DSS and GDPR obligations: N/A for this step.
- Data classification: confidential commercial data of a merchant (amounts, order ids).
- Accepted security debt — merchant identifier is not a secret (closed by step 3), provider notifications are unauthenticated (closed by step 6) — tolerable only under the local-only constraint above; tracked in §11.

## 3. Context and scope

A Merchant asks PayFlow to collect an amount in a supported currency for one of its orders and later reads the payment's status. PayFlow never touches money: it delivers one charge request per payment to the Provider and learns the outcome from the Provider's asynchronous provider notification, which it treats as the source of a final status. In this step the Provider is the mock provider, and both the merchant identity and the provider notification are trusted without proof — the trust boundary is held only by the local-only constraint (§2) until roadmap steps 3 and 6.

<!-- brownfield: scaffold only (commit b98bde0) — three binaries boot, gRPC PaymentService has no RPCs, HTTP router serves /healthz, baseline migration only; docs/architecture-map.md reflects 824ed15 (the scaffold materialized it unchanged) -->

**External systems (in / out):**

| Actor or system | Type | Interaction |
|---|---|---|
| Merchant | Person (external client) | Creates payments and reads them by payment id over gRPC; names itself with a merchant identifier carried alongside each request, not inside payment data |
| Provider | System (external) — played by the mock provider binary in tests and the demo | Receives charge requests over HTTP, keyed by the payment id; answers with an acceptance carrying its provider reference; reports the outcome later as a provider notification naming the payment id |

**Trust boundary.** Everything arriving from the Merchant or the Provider crosses it. In this step the merchant identifier is checked only for existence against the pre-provisioned merchants (proof of ownership arrives with step 3), and provider notifications are not authenticated (authenticity checks, event deduplication and stale-event ordering arrive with step 6). The mock provider's code lives in this repository, but it sits outside the boundary: it talks to PayFlow only through the provider HTTP contract, keeps its own state in memory and never imports PayFlow's domain packages or touches its database ([ADR-0001](adr/0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract.md)).

**C4 Context (L1):**

```mermaid
C4Context
    title walking-payment-path — System Context

    Person(merchant, "Merchant", "Business client that creates payments for its orders and reads their outcome")
    System(payflow, "PayFlow", "Records payments, delivers one charge request per payment to the provider and applies the reported outcome")
    System_Ext(provider, "Provider", "External payment service that moves money; played by the mock provider in tests and the demo")

    Rel(merchant, payflow, "Creates a payment, reads it by payment id", "gRPC, merchant identifier in request metadata")
    Rel(payflow, provider, "Delivers the charge request keyed by the payment id", "HTTP/JSON")
    Rel(provider, payflow, "Sends a provider notification with the charge outcome for a payment id, unsigned until step 6", "HTTP/JSON")
```

## 4. Solution strategy

**Target surfaces:** `backend-service` (the `api` binary: merchant gRPC API + HTTP provider-notification intake) and `worker` (the `worker` binary: delivers charge requests, no request/response surface of its own). No UI surface. Two surfaces follow directly from the three-binary split already fixed by repo [ADR-0002](../../adr/0002-organize-code-by-domain-with-three-binaries.md), so this is recorded inline, not as a new ADR. The mock provider is not a surface of PayFlow: it plays the external Provider ([ADR-0001](adr/0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract.md)), and its work is planned as test infrastructure.

**Top strategic choices (the seeds for ADRs):**

1. **The database hands work over and settles races.** The payment and its one charge request are inserted in one transaction, so a payment never exists without its charge request (AC-15). The charge request is a row in a generic `jobs` table, unique per kind and payment ([ADR-0003](adr/0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment.md)). A final status is applied by one conditional update guarded by `processing`, so the first final outcome wins and a final status never changes ([ADR-0005](adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md)). Serves quality goals 1 and 2 under the repo rule that invariants live in PostgreSQL.
2. **The payment id is the only key across the provider boundary.** It deduplicates repeated charge requests and correlates provider notifications, so an outcome can be applied before PayFlow knows the provider reference ([ADR-0006](adr/0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key.md)). Serves quality goals 1 and 2; closes the early-notification race from the spec's adversarial review.
3. **Merchant identity travels beside the request.** A gRPC metadata entry is resolved by a server interceptor into the request context; handlers and the payment domain never see where it came from, so step 3 swaps only the interceptor ([ADR-0002](adr/0002-carry-merchant-identity-in-grpc-metadata-resolved-by-an-interceptor.md)). Serves the spec goal that later steps never change this step's inputs; resolves spec OQ-1.
4. **This step's mechanisms are deliberately replaceable.** The worker claims due jobs by short polling with a row lock held across the provider call and retries after a fixed 2 s delay with no cap ([ADR-0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md)). Step 8 replaces the claim with a lease and capped back-off; the rules (charge-once, outage never loses a payment) do not change. Serves quality goal 3 (first delivery ≤ 1 s) while keeping step 8's invariant out of this step.

Each tactical decision in later sections should trace to one of these seeds. Tactical decisions that *contradict* a strategic choice are red flags — surface them in §11.

## 5. Building block view

PayFlow keeps the repo's package-by-domain layout (repo ADR-0002): inside a domain package, `<domain>.go` holds types and rules, `service.go` orchestrates, `repository.go` holds hand-written SQL. Transports (`internal/grpcapi`, `internal/httpapi`) only adapt and map errors. Interfaces are declared by the consumer and kept small: for example, the worker declares the `Charger` it needs from `internal/provider`. Binaries meet only in PostgreSQL and over HTTP. This step adds three domain packages (`payment`, `merchant`, `webhook`), the provider client, the worker loop and the mock provider's charge behaviour. It wires them in the three existing `main.go` files.

**Internal decomposition:**

```
api/proto/payflow/v1/        PaymentService: CreatePayment, GetPayment (+ regenerated gen/payflow/v1/)
cmd/api/main.go              wires merchant, payment, webhook, grpcapi (+ merchant interceptor), httpapi
cmd/worker/main.go           wires payment, provider client, worker loop
cmd/mockprovider/main.go     wires mockprovider (notify URL, default mode)
internal/
├── merchant/      merchant.go   Merchant, ErrUnknownMerchant
│                  repository.go lookup of a pre-provisioned merchant by id
├── payment/       payment.go    Payment, Status (5 values), field validation collecting every violation,
│                                sentinels (ErrNotFound, ErrInvalid, ErrAlreadyFinal, …)
│                  service.go    Create, Get (merchant-scoped), ApplyOutcome, RecordAcceptance
│                  repository.go payments SQL; Create inserts the payment and its charge job in one WithTx
├── webhook/       webhook.go    provider notification parsing and validation
│                  service.go    applies an outcome through payment, logs every ignored notification
├── provider/      client.go     HTTP client: Charge → acceptance | retryable failure | refusal
├── worker/        worker.go     poll loop, AC-18 pre-check, outcome classification, fixed-delay retry
│                  repository.go claim (FOR UPDATE SKIP LOCKED), reschedule, close of jobs
├── grpcapi/       server.go     PaymentService handlers, merchant interceptor, domain error → gRPC status
├── httpapi/       router.go     POST provider-notification route → webhook; /healthz
├── mockprovider/  router.go     charge endpoint (dedupe by payment id), notifier, behaviour modes,
│                                control endpoints for tests
└── config/        config.go     new PAYFLOW_* keys (§8)
migrations/                      merchants, payments, jobs (shape from the data-model stage)
test/e2e/                        walking path, outage, charge-once, notification rules
```

**Who owns which table.** `internal/merchant` reads `merchants`. `internal/payment` owns `payments` and inserts the charge job in the create transaction, because "a payment never exists without its charge request" (AC-15) is a payment rule. `internal/worker` owns the claim, reschedule and close SQL on `jobs` ([ADR-0003](adr/0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment.md), [ADR-0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md)). Every change of a payment's status or provider reference goes through `internal/payment`'s repository functions only ([ADR-0005](adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md)). Splitting the jobs SQL this way (insert in `payment`, queue mechanics in `worker`) keeps AC-15 visible in one function and gives step 8 one place to add the lease. It is recorded inline, since the shared contract, the table's shape, is ADR-0003's. When step 7 adds a `status_check` kind, its insert belongs in `payment` too.

**The mock provider** (`internal/mockprovider`, outside PayFlow per ADR-0001) has two route groups. The provider routes take charge requests: they deduplicate by payment id, keep the charge count, provider reference and first acceptance in memory, and in the default `notify` mode send a success notification to PayFlow's intake within 1 s. The test-only `/control` routes switch the behaviour mode (`notify`, `silent`, `unavailable`, `hang`, `drop`) and, for a payment id, read the charge count, every delivery attempt (arrival time and the mode it met) and the time the success notification was sent — the timing source for §10 ([ADR-0007](adr/0007-control-the-mock-provider-through-test-only-http-control-endpoints.md)).

**C4 Container (L2):**

```mermaid
C4Container
    title walking-payment-path — Containers

    Person(merchant, "Merchant", "Creates payments and reads them by payment id")

    Container_Boundary(payflow, "PayFlow") {
        Container(api, "api", "Go, gRPC + chi", "backend-service: merchant gRPC API behind the merchant interceptor, and the HTTP provider-notification intake")
        Container(worker, "worker", "Go", "worker: claims due charge jobs, delivers charge requests, records acceptances, retries after a fixed delay")
        ContainerDb(db, "PostgreSQL", "PostgreSQL 17.6", "merchants, payments, jobs")
    }

    System_Ext(provider, "Provider (mock provider)", "Go HTTP service: deduplicates charges by payment id, sends provider notifications, test-controlled behaviour modes")

    Rel(merchant, api, "Creates a payment, reads it by payment id", "gRPC, x-payflow-merchant-id metadata")
    Rel(api, db, "Inserts payment and charge job in one transaction, reads scoped by merchant, applies final outcome conditionally", "pgx")
    Rel(worker, db, "Claims a due charge job, records acceptance, reschedules or closes the job", "pgx")
    Rel(worker, provider, "Delivers the charge request keyed by payment id", "HTTP/JSON")
    Rel(provider, api, "Sends a provider notification with payment id and outcome", "HTTP/JSON")
```

## 6. Runtime view

Design seeds the three critical flows below; the `sequences` stage then covers every spec §5 acceptance criterion with a flow or a branch. Participants are the §5 containers. Messages are semantic; RPC names, routes and status codes arrive with the `api` stage.

**Critical flow 1: create → charge → notify → read (happy path, with create refusals)** — AC-01 … AC-05, AC-07, AC-09, AC-15

```mermaid
sequenceDiagram
    actor M as Merchant
    participant API as api
    participant DB as PostgreSQL
    participant W as worker
    participant P as Provider (mock)
    M->>API: create payment (amount, currency, order id) with merchant identifier in metadata
    API->>DB: look up the merchant
    alt identifier missing or unknown
        API-->>M: refused, nothing recorded, nothing revealed
    else one or more fields invalid
        API-->>M: invalid argument naming every invalid field
    else transaction fails
        API-->>M: unavailable, try again (no payment created)
    else valid
        API->>DB: one transaction inserts payment (processing) and its charge job (due now)
        DB-->>API: committed
        API-->>M: payment id and status processing
    end
    loop every poll interval (200 ms by default)
        W->>DB: claim one due charge job (FOR UPDATE SKIP LOCKED) and read the payment status
    end
    W->>P: deliver charge request (payment id, amount, currency)
    P-->>W: accepted with provider reference
    W->>DB: record provider reference if none yet, close job as delivered, commit
    P->>API: provider notification (payment id, succeeded) within 1 s of acceptance
    API->>DB: set status succeeded where status is processing
    DB-->>API: one row updated
    API-->>P: acknowledged after commit
    M->>API: read payment by id
    API->>DB: select payment by id and merchant
    API-->>M: status succeeded, amount, currency, order id
```

**Critical flow 2: delivering a charge request — outage, refusal, already-final** — AC-13, AC-14, AC-18

```mermaid
sequenceDiagram
    participant W as worker
    participant DB as PostgreSQL
    participant P as Provider (mock)
    W->>DB: begin, claim one due charge job and read the payment status
    alt payment already final
        W->>DB: close job as skipped, log why, no delivery
    else payment processing
        W->>P: deliver charge request keyed by payment id
        alt connection fails, provider internal failure, or no reply within the provider timeout
            W->>DB: count the attempt, next attempt in 2 s, payment stays processing
        else provider refuses the request as invalid
            W->>DB: close job as refused, log, payment stays processing until step 7
        else accepted, first time or a repeat answered with the original reference
            W->>DB: store provider reference if none, log a conflict if it differs, close job as delivered
        end
    end
    alt recording, closing or commit succeeds
        W->>DB: commit, which releases the job row lock
    else it fails after the provider call
        W->>DB: roll back, then in a separate statement count the attempt, next attempt in 2 s, only if the job is still pending, due and unlocked
    end
```

How the worker classifies a delivery attempt (`internal/provider` returns the class, `internal/worker` acts on it):

| Provider answer | Class | Effect |
|---|---|---|
| connection fails, 5xx, or no reply within `PAYFLOW_PROVIDER_TIMEOUT` (default 2 s) | retryable | attempt counted, next attempt 2 s after this one ended, payment stays processing (AC-13) |
| 2xx whose body cannot be read or carries no provider reference | retryable | same as above. Safe, because a repeat returns the original acceptance (ADR-0006) |
| 4xx — the provider refuses the request as invalid | refused | job closed as refused, logged, not retried. The payment stays processing until step 7 decides its outcome (spec §3) |
| 2xx with a provider reference | accepted | reference stored if none yet. A different reference is logged as a conflict and never replaces the first (AC-14) |

The same charge job is retried after each fixed delay; a retry is never a new charge request. The payment row is read without a lock, so a notification can apply an outcome while a delivery is in flight. If the worker dies mid-call, the transaction rolls back and the job is due again, and the mock answers the repeat with its first acceptance ([ADR-0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md), [ADR-0006](adr/0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key.md)).

**Critical flow 3: provider notification intake** — AC-09, AC-09b, AC-10, AC-11, AC-12, AC-12b, AC-16, AC-17

```mermaid
sequenceDiagram
    participant P as Provider (mock)
    participant API as api
    participant DB as PostgreSQL
    P->>API: provider notification (payment id, outcome)
    alt payment id missing or malformed, or outcome not succeeded, declined or failed
        API-->>P: acknowledged, log malformed notification ignored
    else well-formed
        API->>DB: set status to the outcome where id matches and status is processing
        alt database cannot record the effect
            API-->>P: not acknowledged, payment unchanged, a redelivery is handled as new
        else one row updated
            API-->>P: acknowledged after commit
        else no row updated
            API->>DB: read the payment status by id
            alt no such payment
                API-->>P: acknowledged, log notification for unknown payment ignored
            else already final
                API-->>P: acknowledged, log notification for final payment ignored
            end
        end
    end
```

The outcome is applied by one conditional update ([ADR-0005](adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md)). Of two concurrent outcomes, exactly one updates a row and the other takes the "already final" branch (AC-12b). A notification that arrives before the worker records the acceptance still applies. The later acceptance only fills the empty provider reference and never touches the status (AC-10). Every ignored notification leaves one structured log entry with the payment id it named, when it named one.

The mock provider makes exactly one delivery attempt per notification and ignores the answer; it never redelivers on its own. Redelivery (AC-09b) is a test action. A notification lost while PayFlow's api is down therefore leaves the payment processing until step 7's status checks (spec OQ-3, §11).

The flows below were added by the `sequences` stage to cover the acceptance criteria the three design flows leave implicit. They use generic participants: `client` is the Merchant, `service (merchant API)` and `service (notification intake)` are the api container, `service (worker)` is the worker container, `data-store` is the database and `external-system (provider)` is the Provider. Every `persists` / `reads` note names what the `data-model` stage must index.

### Flow 4: read a payment, scoped to the merchant

US-02 — AC-05 (read), AC-06, AC-07, AC-08

```mermaid
sequenceDiagram
    autonumber
    actor C as client (Merchant)
    participant S as service (merchant API)
    participant D as data-store

    Note over C,S: Precondition: merchants A and B are pre-provisioned, a payment may exist for either
    C->>S: read payment by id, merchant identifier carried beside the request
    S->>D: look up the merchant by identifier
    Note over S,D: reads merchants by identifier (informs data-model indexes)
    D-->>S: merchant or none
    alt identifier missing or matches no merchant
        S-->>C: refused as unknown merchant, nothing read, nothing revealed
    else id is not a well-formed payment id
        S-->>C: no such payment
    else well-formed id
        S->>D: read payment by id and merchant
        Note over S,D: reads payments by id and merchant id (informs data-model indexes)
        D-->>S: payment or none
        alt no payment (none with that id, or it belongs to another merchant)
            S-->>C: no such payment, the identical answer in both cases
        else the merchant's own payment
            S-->>C: status, amount, currency and order id
        end
    end
    Note over C,S: Postcondition: nothing is written, and no answer reveals another merchant's payment
```

The status read is `processing` until a provider notification records a final status, then that final status (AC-07). The three "no such payment" answers, for a malformed id, an unknown id and another merchant's id, are byte-identical (§8, QG-5).

### Cross-cutting: notification races

US-03, US-04 — AC-10, AC-12b

```mermaid
sequenceDiagram
    autonumber
    participant W as service (worker)
    participant X as external-system (provider)
    participant N as service (notification intake)
    participant D as data-store

    Note over W,D: Precondition: a processing payment whose charge request is being delivered
    W->>X: deliver the charge request keyed by payment id
    X->>N: provider notification for the payment id, outcome succeeded, before the acceptance reaches the worker
    N->>N: idempotency key is the payment id, an outcome applies only while the payment is processing
    N->>D: set succeeded where status is processing
    Note over N,D: persists payment status succeeded, the notification never sets the provider reference
    N-->>X: acknowledged after commit
    X-->>W: accepted with provider reference
    W->>D: store the provider reference if empty, the status is never touched
    Note over W,D: persists provider reference only, the status stays succeeded
    Note over X,D: Separately, two final outcomes for one processing payment arrive at the same time
    par first notification
        X->>N: provider notification, outcome A
        N->>D: set A where status is processing
    and second notification
        X->>N: provider notification, outcome B
        N->>D: set B where status is processing
    end
    Note over N,D: exactly one conditional update changes the row, the first one recorded wins
    alt this notification's update changed the row
        N-->>X: acknowledged after commit
    else no row changed
        N->>D: read the payment status by id
        Note over N,D: reads payments by id (informs data-model indexes)
        N-->>X: acknowledged, log notification for final payment ignored
    end
    Note over X,N: a notification that is not acknowledged is redelivered by the provider and handled as new (AC-09b), the mock never redelivers on its own, no dead-letter in this step
    Note over W,D: Postcondition: exactly one final outcome is recorded, and recording the acceptance never changes the status
```

Both races are settled by the same conditional update guarded by `processing` (ADR-0005) and the "set if empty" update of the provider reference (§8). Neither needs a lock shared between the worker and the notification intake.

### Cross-cutting: provider outage and recovery

US-05 — AC-13

```mermaid
sequenceDiagram
    autonumber
    actor C as client (Merchant)
    participant S as service (merchant API)
    participant W as service (worker)
    participant D as data-store
    participant X as external-system (provider)
    participant N as service (notification intake)

    Note over W,X: Precondition: a processing payment has its charge job due, and the provider is unreachable
    loop for at least three retry intervals while the provider is unreachable
        W->>D: claim the due charge job and read the payment status
        Note over W,D: reads charge jobs by kind and next-attempt time (informs data-model indexes)
        W->>W: idempotency key is the payment id, so this is the same charge request, never a new one
        W->>X: deliver the charge request keyed by payment id
        X--xW: connection fails, internal failure, or no reply within the provider timeout
        W->>D: count the attempt, next attempt 2 s after this one ended, payment stays processing
        Note over W,D: persists job attempt count and next-attempt time
        opt the merchant reads the payment during the outage
            C->>S: read payment by id
            S-->>C: status processing, never a failure caused by the outage
        end
    end
    Note over W,X: retry after a fixed 2 s delay with no attempt cap in this step (cap and back-off arrive with step 8)
    W->>D: claim the due charge job again
    W->>X: deliver the same charge request keyed by payment id
    alt the provider refuses the request as invalid (the terminal branch of this step, no dead-letter queue)
        X-->>W: refused
        W->>D: close the job as refused, log it, payment stays processing until step 7
        Note over W,D: persists job closed as refused
    else the provider is back and accepts
        X-->>W: accepted with provider reference
        W->>D: store the provider reference if none, close the job as delivered
        Note over W,D: persists provider reference and job closed as delivered
        X->>N: provider notification for the payment id, outcome succeeded
        N->>D: set succeeded where status is processing
        Note over N,D: persists payment status succeeded
        N-->>X: acknowledged after commit
        C->>S: read payment by id
        S-->>C: status succeeded
    end
    Note over C,X: Postcondition: the payment was never lost and never failed because of the outage, and one charge request was delivered repeatedly
```

There is no dead-letter after N failures in this step: a charge request that keeps failing is retried every 2 s until the provider answers (R8). The only terminal branch is the provider refusing the request as invalid, which the mock never does for a well-formed request (R9). The three outage shapes map to the mock modes `drop`, `unavailable` and `hang` (QG-2).

### Cross-cutting: repeated delivery after a lost acceptance

US-06 — AC-14 (with the AC-18 skip when the payment turned final meanwhile)

```mermaid
sequenceDiagram
    autonumber
    participant W as service (worker)
    participant D as data-store
    participant X as external-system (provider)

    Note over W,X: Precondition: a processing payment whose charge job is due, and the provider is reachable
    W->>D: claim the due charge job and read the payment status
    W->>X: deliver the charge request keyed by payment id
    X->>X: charge once and remember the acceptance under the payment id
    X--xW: the acceptance never arrives (no reply in time, or the worker stops mid-call)
    W->>D: count the attempt as retryable, next attempt in 2 s
    Note over W,D: persists job attempt count and next-attempt time (if the worker stopped, the rollback leaves the job due)
    Note over W,X: retry after the fixed 2 s delay with the same charge request, no dead-letter in this step
    W->>D: claim the due charge job and read the payment status
    alt the payment became final meanwhile
        W->>D: close the job as skipped, log why, no delivery
        Note over W,D: persists job closed as skipped
    else the payment is still processing
        W->>X: deliver the same charge request keyed by payment id
        X->>X: idempotency key is the payment id, already charged, so no second charge
        X-->>W: the original acceptance with the original provider reference
        alt no provider reference recorded yet, or the same one
            W->>D: store the provider reference if empty, close the job as delivered
            Note over W,D: persists provider reference (set once) and job closed as delivered
        else a different provider reference is already recorded
            W->>D: keep the first reference, log the conflict, close the job as delivered
            Note over W,D: persists job closed as delivered, provider reference unchanged
        end
    end
    Note over W,X: Postcondition: the provider took the money at most once, and the payment holds at most one provider reference
```

The provider's deduplication by payment id is what makes every retry safe (ADR-0006). The test reads the mock's charge count for the payment id and expects 1 (QG-2).

### Acceptance-criteria coverage

Every spec §4 user story maps to at least one flow, and every §5 acceptance criterion to a flow or a branch. None is a non-runtime N/A.

| User story | Flows |
|---|---|
| US-01 Create a payment | Critical flow 1 |
| US-02 Read a payment's status | Critical flow 1 (read), Flow 4 |
| US-03 Report a charge outcome | Critical flows 1 and 3, Cross-cutting: notification races |
| US-04 Ignore notifications that change nothing | Critical flow 3, Cross-cutting: notification races |
| US-05 Survive a provider outage | Critical flow 2, Cross-cutting: provider outage and recovery |
| US-06 Charge exactly once | Critical flow 2, Cross-cutting: repeated delivery after a lost acceptance |

| AC | Shown by |
|---|---|
| AC-01 | Critical flow 1, `valid` branch |
| AC-02, AC-03, AC-04, AC-04b | Critical flow 1, `one or more fields invalid` branch |
| AC-05 | Critical flow 1, `identifier missing or unknown` branch (create); Flow 4, first branch (read) |
| AC-06 | Flow 4, `no payment` branch |
| AC-07 | Critical flow 1 (final read); Flow 4, `own payment` branch |
| AC-08 | Flow 4, `not a well-formed payment id` and `no payment` branches |
| AC-09 | Critical flow 1 (notification); Critical flow 3, `one row updated` branch |
| AC-09b | Critical flow 3, `database cannot record the effect` branch |
| AC-10 | Cross-cutting: notification races, first part |
| AC-11 | Critical flow 3, `no such payment` branch |
| AC-12 | Critical flow 3, `already final` branch |
| AC-12b | Cross-cutting: notification races, `par` block and its `alt` |
| AC-13 | Critical flow 2, retryable branch; Cross-cutting: provider outage and recovery |
| AC-14 | Critical flow 2, accepted branch; Cross-cutting: repeated delivery after a lost acceptance |
| AC-15 | Critical flow 1, `transaction fails` branch |
| AC-16 | Critical flow 3, `one row updated` branch (any outcome) |
| AC-17 | Critical flow 3, malformed branch |
| AC-18 | Critical flow 2, `payment already final` branch; Cross-cutting: repeated delivery, first branch |

### Flags from the sequences stage

- **No dead-letter branch.** The async template expects a dead-letter after N failed attempts. This step deliberately retries charge requests without a cap ([ADR-0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md), R8). The only terminal job states are refused and skipped. Step 8 owns the cap, so no new ADR is needed.
- **Participants.** The new flows add no participant beyond §5. `service (merchant API)` and `service (notification intake)` are two roles of the `api` container. No message bus is drawn: the jobs table is the only hand-off (§8 Events).
- **Hints for `data-model`.** The `persists` / `reads` notes ask for: a merchant lookup by identifier, a payment read by id and merchant id, a payment read and conditional update by id, due charge jobs found by kind and next-attempt time, one job per kind and payment (ADR-0003), a job attempt count and closed state (delivered, skipped or refused), and a provider reference that is set once. Critical flows 1–3 come from `design` and carry no persist notes. Read their messages for the same writes.

## 7. Deployment view

The step runs only on the developer's machine and in CI, using `docker-compose.yml`: `postgres` (17.6), a one-shot `migrate` job, a new one-shot `seed` job that inserts the pre-provisioned merchants ([ADR-0010](adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md)), then one replica each of `api`, `worker` and `mockprovider`. This step changes the compose file so that every published port is bound to `127.0.0.1` (today they are published on all interfaces) (`127.0.0.1:9090:9090`, `127.0.0.1:8080:8080`, `127.0.0.1:8081:8081`, `127.0.0.1:5432:5432`): this enforces the local-only constraint (§2) under which the unauthenticated merchant identifier, the unsigned notification intake and the mock's `/control` routes are tolerable. Inside the compose network the services reach each other by service name. The end-to-end suite runs against this same stack in CI ([ADR-0008](adr/0008-run-end-to-end-tests-against-the-docker-compose-stack.md)).

**New configuration** (validated at start-up, fail fast; the retry delay is the spec §6 NFR value; the poll interval and provider timeout are design defaults (ADR-0004, §6) chosen to meet the spec's 1 s first-delivery and 5 s end-to-end targets):

| Binary | Variable | Default | Meaning |
|---|---|---|---|
| worker | `PAYFLOW_PROVIDER_URL` | required (compose: `http://mockprovider:8081`) | base URL for charge requests |
| worker | `PAYFLOW_PROVIDER_TIMEOUT` | `2s` | a delivery attempt with no reply by then counts as "no reply in time" |
| worker | `PAYFLOW_WORKER_POLL_INTERVAL` | `200ms` | how often the worker looks for a due charge job (first delivery ≤ 1 s) |
| worker | `PAYFLOW_WORKER_RETRY_DELAY` | `2s` | fixed delay between deliveries of the same charge request |
| mockprovider | `PAYFLOW_MOCKPROVIDER_NOTIFY_URL` | required (compose: the api's notification route on `http://api:8080`) | where provider notifications are sent |
| mockprovider | `PAYFLOW_MOCKPROVIDER_MODE` | `notify` | starting behaviour mode (ADR-0007) |

**Readiness before end-to-end scenarios** (resolves spec OQ-3). A provider notification lost while the api is unavailable leaves its payment processing until step 7. This is accepted for the end-to-end test and the demo. The suite starts a scenario only when the `migrate` and `seed` jobs have completed, the api's gRPC health check reports SERVING, the api and mock `/healthz` answer 200, and the worker has written its structured `worker ready` log entry (emitted after its first successful database round-trip). Worker readiness does not affect correctness, since a charge job simply waits in the database, but it keeps cold start-up out of the 5 s measurement.

**Monitoring:**
- Metrics: none in this step; metrics and tracing are roadmap "Advanced" scope.
- Logs: `slog` JSON to stdout, collected by `docker compose logs`. Events that tests and the Owner rely on: payment created; charge attempt with `job_id`, attempt number and class (retryable / refused / accepted); acceptance recorded; provider-reference conflict; charge job skipped because the payment is final; notification applied; notification ignored with its reason (malformed / unknown payment / already final); `worker ready`.
- Alerts: N/A — no shared environment to page on; a charge job whose attempt count keeps growing is visible only in logs until step 8 caps retries (§11).
- Tracing: N/A (roadmap "Advanced").

**Scaling thresholds:**
- One replica of each binary. Load testing and throughput targets are out of scope (spec §6 NFR: N/A).
- `SKIP LOCKED` already lets several worker loops share the jobs table. Each loop holds one pool connection for up to `PAYFLOW_PROVIDER_TIMEOUT` per attempt ([ADR-0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md)), so the worker's pool must stay larger than its number of concurrent loops. Step 8's lease removes this coupling.

## 8. Crosscutting concepts

The repo's conventions apply unchanged ([`CLAUDE.md`](../../../CLAUDE.md), [`docs/architecture-map.md`](../../architecture-map.md) §Conventions); the rows below add what this feature defines on top of them.

| Concept | Convention | Where defined |
|---|---|---|
| Logging | `slog` JSON to stdout, one entry per event. Fields `payment_id`, `merchant_id`, `job_id`, `provider_reference` where known, plus `event`, `reason`, `attempt`, `class`. Amount, currency and order id are logged too, on create and on delivery attempts (Owner's choice for easier debugging; the exposure is a §11 risk). Every ignored notification and every skipped or refused charge job logs its reason (AC-11, AC-12, AC-17, AC-18). | CLAUDE.md §Config and logging; here |
| Authentication | Merchant: identifier in gRPC metadata `x-payflow-merchant-id`, resolved by a unary server interceptor in `internal/grpcapi` against `internal/merchant`; missing or unknown → refused before any handler runs, nothing recorded ([ADR-0002](adr/0002-carry-merchant-identity-in-grpc-metadata-resolved-by-an-interceptor.md)). Provider notifications: none until step 6. Mock `/control` routes: none (loopback only). | ADR-0002; §2 |
| Authorization / tenant scoping | Every merchant-facing query is filtered by the merchant id taken from the request context, never from the message. A payment of another merchant, a payment that does not exist and a malformed payment id all get the identical not-found answer (AC-06, AC-08). The provider-notification path is not merchant-facing and is keyed by payment id alone. | repo ADR-0003; here |
| Error handling | Domain sentinels, wrapped with `%w`, translated only in `internal/grpcapi` into a gRPC status plus `google.rpc.ErrorInfo` with a stable reason. Invalid input → `INVALID_ARGUMENT`, reason `INVALID_PAYMENT`, plus `google.rpc.BadRequest` with one field violation per invalid field (AC-04b). Not found / foreign / malformed id → `NOT_FOUND`, reason `PAYMENT_NOT_FOUND`, identical text. Missing or unknown merchant → `UNAUTHENTICATED`, reason `MERCHANT_UNKNOWN`. Payment and charge job could not be recorded → `UNAVAILABLE`, reason `TRY_AGAIN` (AC-15). Anything else → `INTERNAL`. Reasons are contract: later steps may add reasons, never rename or repurpose one. The HTTP notification intake answers 2xx once the effect is recorded or the notification is deliberately ignored, and 5xx when the effect could not be recorded (AC-09b). | repo ADR-0004; here |
| Validation | `internal/payment` validates all fields and returns every violation at once. Amount is an `int64` count of minor units, 1 … 99 999 999 999. Currency is a plain string, exactly `UAH`, `USD` or `EUR` ([ADR-0009](adr/0009-accept-the-currency-as-a-plain-string-validated-against-the-supported-set.md)). Order id must be non-empty, not only whitespace (`unicode.IsSpace`), at most 64 characters counted as Unicode code points (`utf8.RuneCountInString`, the same count as PostgreSQL's `char_length`), and contains no NUL character (PostgreSQL text cannot hold one), and is stored exactly as sent. CHECK constraints mirror each rule; a CHECK on payments or a data exception that still fires on create is answered INTERNAL, not TRY_AGAIN (review R4), and status is limited to the five values. | repo ADR-0003; ADR-0009; here |
| Status transitions | A final status is applied only by the payment repository's conditional update guarded by `processing`; the provider reference only by its "set if empty" update. No other code writes these columns. | [ADR-0005](adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md) |
| ID strategy | UUIDv7 generated in Go (`uuid.NewV7()`) for payments and jobs, stored as `uuid`. The provider reference is the provider's opaque text. | repo ADR-0003 |
| Time | Database time is authoritative: `created_at`, `updated_at` and a job's next-attempt time are computed in SQL (`now()`; `clock_timestamp() + retry delay` for the next attempt, so the delay counts from the end of the attempt, not the start of the claim transaction), so a skewed worker clock cannot shift retries. | here |
| Transactions | Create = one `postgres.WithTx` (payment + charge job). Worker = one transaction per attempt, holding the job row lock across the provider call ([ADR-0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md)). An attempt that fails after the provider call (recording the acceptance, closing or committing) is rolled back, and the job is then pushed back by the retry delay in one statement of its own that skips a job another worker holds, closed or already rescheduled. Applying an outcome = one statement, no explicit transaction. | here |
| Configuration | `PAYFLOW_*` env vars, validated at start-up, fail fast. New keys are listed in §7. | `internal/config`; §7 |
| Internationalisation | N/A — English error messages and logs. | — |
| Observability | Logs only; metrics and tracing are roadmap "Advanced". | §7 |
| Events | N/A — no event bus; the jobs table is the only asynchronous hand-off between binaries ([ADR-0003](adr/0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment.md)). | — |
| Rate limiting | N/A — out of scope per the roadmap (spec §6.1 abuse cases). | — |

## 9. Architecture decisions

| # | Title | Status | Section |
|---|---|---|---|
| [0001](adr/0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract.md) | Keep the mock provider outside PayFlow, behind the provider HTTP contract | Accepted | §3 |
| [0002](adr/0002-carry-merchant-identity-in-grpc-metadata-resolved-by-an-interceptor.md) | Carry merchant identity in gRPC metadata, resolved by a server interceptor | Accepted | §4 |
| [0003](adr/0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment.md) | Queue charge requests in a generic jobs table, unique per kind and payment | Accepted | §4 |
| [0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md) | Claim jobs by short polling, with a row lock held across the provider call | Accepted | §4 |
| [0005](adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md) | Apply final outcomes with one conditional update guarded by `processing` | Accepted | §4 |
| [0006](adr/0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key.md) | Use the payment id as the provider's deduplication and correlation key | Accepted | §4 |
| [0007](adr/0007-control-the-mock-provider-through-test-only-http-control-endpoints.md) | Control the mock provider through test-only HTTP control endpoints | Accepted | §5 |
| [0008](adr/0008-run-end-to-end-tests-against-the-docker-compose-stack.md) | Run end-to-end tests against the docker compose stack | Accepted | §7 |
| [0009](adr/0009-accept-the-currency-as-a-plain-string-validated-against-the-supported-set.md) | Accept the currency as a plain string validated against the supported set | Accepted | §8 |
| [0010](adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md) | Provision merchants with a seed fixture, not a migration | Accepted | §11 |

ADR files live under `docs/features/walking-payment-path/adr/NNNN-<title>.md`. Project-wide decisions this feature builds on are the repo ADRs in [`docs/adr/`](../../adr/) (0001 Go + PostgreSQL, 0002 package-by-domain with three binaries, 0003 invariants in PostgreSQL, 0004 gRPC for merchants + HTTP for webhooks).

## 10. Quality requirements

Each top-3 goal from §1 expanded into a full scenario, followed by two supporting scenarios that cover the remaining spec §6 NFR rows and §7 KPIs. Quoted numbers are verbatim from spec §6 / §7.

**Timing sources for every scenario.** The mock provider records, per payment id, the arrival time of every delivery attempt (with the mode it was in), its charge count and the time it sent the success notification. Tests read these from its `/control` routes ([ADR-0007](adr/0007-control-the-mock-provider-through-test-only-http-control-endpoints.md); exact payload fixed by the `api` stage). The test client records the create acknowledgement and each read. All compose containers share the host clock.

**QG-1. Status integrity**
- **When:** two final outcomes for the same processing payment arrive at the same time (possibly different outcomes); a provider notification arrives for a payment already in a final status; a success notification arrives before the worker has recorded the provider's acceptance; a final payment's charge job comes due.
- **Then:** exactly one final outcome is applied, the first one recorded; every other notification is acknowledged, changes nothing and leaves a structured log entry with its reason; the late acceptance stores the provider reference and leaves the status unchanged; the charge job of a final payment is closed without delivery. "Final-status regressions: 0".
- **How verify:** the spec's "invariant tests (AC-10, AC-12, AC-12b, AC-18)": integration tests on a Testcontainers PostgreSQL. (a) N goroutines apply different final outcomes to one payment at once and exactly one update reports a changed row, while the stored status equals that one. (b) The acceptance is recorded after a succeeded notification and the status stays succeeded. (c) A notification for a final payment leaves the row byte-identical. (d) A job whose payment is final is closed as skipped and the mock's attempt list for that payment stays empty.

**QG-2. Charge-once under retries; an outage never loses a payment**
- **When:** the charge request cannot get through for at least three retry intervals, in each of AC-13's three ways (mock modes `drop` → connection fails, `unavailable` → provider internal failure, `hang` → no reply within the 2 s provider timeout), and the mock is then switched back to `notify`; separately, a charge request the provider has already accepted is delivered again.
- **Then:** the payment stays processing throughout, the merchant's reads never show a failure, and it reaches succeeded once the provider is back. Retries follow the "fixed 2 s delay between deliveries of the same charge request, no attempt cap (cap = step 8)". Design reading: the delay runs from the end of one attempt to the start of the next, so in `hang` mode, where an attempt ends at the 2 s design-default provider timeout, consecutive arrivals at the mock are further apart than 2 s. Every attempt carries the same payment id, so a retry is never a new charge request. "Charges per payment at provider: at most 1".
- **How verify:** the spec's "outage test (AC-13), provider down ≥ 3 intervals", run once per mode on the compose stack: the mock's attempt list shows ≥ 3 failed attempts, each separated from the previous attempt's end by ≥ 2 s (the upper tolerance is set by the `plan-tests` stage), then one accepted attempt, and a final read shows succeeded. For AC-14 the test makes the worker deliver again after an acceptance and reads the mock's charge count: 1, with the same provider reference returned both times and stored once.

**QG-3. End-to-end timeliness**
- **When:** on the compose stack with the mock in its default `notify` mode, after the readiness wait in §7, a Merchant creates a valid payment and polls it by id.
- **Then:** "Charge request first delivery attempt ≤ 1 s after create acknowledgement"; "Mock provider success notification (default mode) sent ≤ 1 s after acceptance"; "Create → succeeded ≤ 5 s from create acknowledgement, on every run".
- **How verify:** the end-to-end test in CI compares the test's create-acknowledgement time with the mock's first-attempt arrival time and notification send time, and the time of the first read showing succeeded. KPI: "20 of 20 consecutive CI runs green within 2 weeks of merge", each within 5 s.

**QG-4. Merchant API latency** (supporting)
- **When:** on the local compose stack, one merchant issues 100 sequential creates, then 100 reads by id.
- **Then:** "Create acknowledged, p95 ≤ 200 ms"; "Read by id, p95 ≤ 100 ms".
- **How verify:** the spec's "integration test: 100 sequential creates, local stack" and "same test, 100 reads": the test records each call's client-side latency, computes p95 and fails when a threshold is exceeded.

**QG-5. Merchant isolation** (supporting)
- **When:** merchant A reads a payment of merchant B, a well-formed id that matches no payment, and a malformed id; a request arrives with no merchant identifier or an unknown one.
- **Then:** the three reads get byte-identical answers: same status code, same `PAYMENT_NOT_FOUND` reason, same message. The unidentified request is refused with `MERCHANT_UNKNOWN`, and nothing is recorded or revealed (AC-05, AC-06, AC-08).
- **How verify:** integration test with two pre-provisioned merchants comparing the three serialized error answers for equality, plus a row count before and after the refused requests.

**KPI check — no payment left behind.** At the end of every end-to-end run the suite counts the payments it created that are still processing, excluding those that scenarios deliberately leave processing (marked by a dedicated test merchant or order-id prefix chosen by `plan-tests`). The count must be 0 ("Payments left in processing after the end-to-end suite … target: 0 on every CI run").

## 11. Risks and technical debt

<!-- Severity literals: Low / Medium / High for regular risks; "Open question" for rows created by a Save-as-OQ resolution. No decision in this walk was saved as an open question. -->

| Risk / debt | Severity | Mitigation | Owner |
|---|---|---|---|
| R1 — Unsigned provider-notification intake: anyone who can reach the api's HTTP port can mark a processing payment succeeded | High | Ports bound to `127.0.0.1` (§2, §7); final statuses cannot be overwritten (ADR-0005); a payment made final is never charged afterwards (AC-18). Closed by roadmap step 6 (authenticity, event dedupe, stale-event ordering) | Ksym Owly |
| R2 — The merchant identifier is not a secret: a caller can act as any merchant whose id it knows | Medium | Loopback-only ports; the identifier lives only in metadata, so step 3 replaces the interceptor alone (ADR-0002) | Ksym Owly |
| R3 — A provider notification lost while the api is down leaves the payment processing until step 7 (spec OQ-3, accepted) | Medium | End-to-end scenarios start only after readiness (§7); never stop the api mid-flow in the demo; step 7's status checks recover it | Ksym Owly |
| R4 — A status `UPDATE` written without the `processing` predicate would bypass "first final wins" (QG-1) | Medium | Status and provider reference are written only by the payment repository's dedicated functions (§8); concurrency integration test (QG-1); a review checklist item | Ksym Owly |
| R5 — End-to-end tests on the compose stack: image builds add minutes, and start-up jitter on CI threatens the 20/20 KPI and the 5 s budget (ADR-0008) | Medium | CI layer caching; readiness wait before timing; sequential scenarios; whether end-to-end tests get their own build tag and make target (so `make test-integration` does not build images) is a `tasks`-stage choice (ADR-0008); if chosen, `docs/architecture-map.md` is updated with it | Ksym Owly |
| R6 — The p95 latency test (QG-4) is noisy on a shared CI runner | Low | 100 sequential calls after a warm-up; if it flakes, run it as its own CI job and track the trend | Ksym Owly |
| R7 — The row lock held across the provider call ties up one pool connection per in-flight attempt; many workers facing a slow provider can exhaust the pool (ADR-0004) | Low | One worker replica; pool larger than the number of worker loops (§7); step 8 replaces the claim with a lease | Ksym Owly |
| R8 — Retries have no cap: a permanent outage or a provider that keeps returning an unreadable 2xx retries forever | Low | Attempt count and class in every log entry (§7); step 8 adds capped back-off | Ksym Owly |
| R9 — A charge request the provider refuses as invalid leaves its payment processing indefinitely | Low | The mock never refuses a well-formed request; the refusal is logged; step 7 decides the outcome | Ksym Owly |
| R10 — Amount and order id are written to logs and CI artifacts (Owner's choice, §8); a merchant breaking the "no personal data in the order id" rule would leak it there | Low | Only synthetic test data while local-only; revisit before any non-local deployment | Ksym Owly |
| R11 — The mock's charge records live in memory; restarting the mock mid-scenario invalidates the charge-once check (ADR-0001) | Low | Outages are simulated with modes, not restarts (ADR-0007); no restart policy for the mock in compose | Ksym Owly |
| R12 — The mock's `/control` routes are unauthenticated | Low | Loopback-only port; the mock never runs outside the local stack | Ksym Owly |
| R13 — Documentation drift: `docs/architecture-map.md` reflects `824ed15` and was hand-corrected in §3; `docs/roadmap.md` and `docs/spikes.md` still say `POST /payments` | Low | Run `/sdd:survey` after this step ships, and `/sdd:roadmap` to refresh the zones | Ksym Owly |
| R14 — Spec OQ-2 (where pre-provisioned merchants come from) — resolved here | Low | Seed fixture applied by a compose `seed` service and by `internal/testutil`; table in a migration, rows not ([ADR-0010](adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md)) | Ksym Owly |

**Accepted debt (acceptable in v1, plan to fix later):**
- Unauthenticated provider notifications (R1) — closed by roadmap step 6.
- Non-secret merchant identifier (R2) — closed by roadmap step 3.
- A lost notification or a refused charge leaves a payment processing (R3, R9) — closed by roadmap step 7.
- Row lock held across the provider call and uncapped fixed-delay retries (R7, R8) — closed by roadmap step 8.
- Commercial data in logs (R10) — tolerated while the stack is local-only.

## 12. Glossary

Terms from the project glossary ([`CONTEXT.md`](../../../CONTEXT.md)) are used verbatim. Terms marked *(new)* were introduced by this design and are not in `CONTEXT.md` yet — candidates for a `/sdd:glossary walking-payment-path` follow-up.

| Term | Meaning |
|---|---|
| Merchant | A business client of PayFlow that asks to collect payments for its orders and reads their outcome. Not the payer. |
| Payment | PayFlow's record of one merchant request to collect an amount in a currency for one order, carrying its payment status. Not money and not a charge request. |
| Payment status | processing, succeeded, declined, failed or unknown. All five are part of the contract from this step; only step 7 produces unknown. |
| Final status | succeeded, declined or failed; once reached it never changes. Not unknown. |
| Order id | The merchant's own identifier of the order a payment pays for. Not the payment id. |
| Charge request | PayFlow's request asking the Provider to take a payment's amount, keyed by the payment id; a retry delivers the same charge request again. Stored as a job of kind `charge` (ADR-0003). |
| Provider | The external payment service that moves money; played by the mock provider. Not PayFlow. |
| Provider notification | The Provider's asynchronous message reporting a charge outcome for a payment id; the first final result recorded wins. Not the Provider's immediate reply to a charge request. |
| Provider reference | The Provider's own identifier for a charge, kept for later lookups; recorded once and never replaced. Not the payment id and not used for correlation (ADR-0006). |
| Job *(new)* | A row in the `jobs` table: one unit of background work for one payment, unique per kind and payment. In this step the only kind is `charge`. |
| Acceptance *(new)* | The Provider's immediate positive reply to a charge request, carrying the provider reference. Not an outcome: the payment stays processing until a provider notification arrives. |
| Delivery attempt *(new)* | One try by the worker to send a charge request, classified as retryable, refused or accepted (§6). |
| Acknowledged notification *(new)* | A provider notification answered with a 2xx: its effect is recorded, or it was deliberately ignored and logged. A notification whose effect could not be recorded is not acknowledged. |
| Mock mode *(new)* | The mock provider's behaviour switch: `notify` (default), `silent`, `unavailable`, `hang`, `drop` (ADR-0007). |
| Merchant interceptor *(new)* | The gRPC server interceptor that turns the `x-payflow-merchant-id` metadata into the request's merchant, or refuses the request (ADR-0002). |
| Pre-provisioned merchant *(new)* | A merchant that exists before any request, inserted by the seed fixture (ADR-0010). |

