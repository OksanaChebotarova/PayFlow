---
id: T16
title: "Wire cmd/api and cmd/worker with the new services and the worker's PAYFLOW_* settings"
layer: "wiring"
deps: ["T7", "T8", "T10", "T13"]
blocks: ["T17"]
acs: ["AC-01", "AC-09"]
files_hint: ["cmd/api/main.go", "cmd/worker/main.go", "internal/config/config.go", "internal/config/config_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T16 — Wire cmd/api and cmd/worker with the new services and the worker's PAYFLOW_* settings

## Place in the sequence

- **Blocked by:** T7 — CreatePayment RPC, T8 — GetPayment RPC, T10 — Notification route, T13 — Worker loop · **Blocks:** T17 — Compose stack · **Wave:** 7.
- **Lane:** shares `internal/config/config.go` with T15 — serialized.

## Why (user story)

> **As a** Merchant
> **I want** to ask PayFlow to collect an amount in a supported currency for one of my orders
> **So that** I get a payment id and know the charge is under way without waiting for the provider
>
> — `spec.md §4, US-01, verbatim` · full text: [spec.md](../spec.md)

This task assembles the parts into running binaries so a payment can travel the whole path.

## Inlined context

> All wiring is explicit constructor injection in `main.go`; no DI framework, no package-level globals. [...] Env vars with the `PAYFLOW_` prefix, validated at start-up.
>
> — `CLAUDE.md §Layout, §Config and logging, abridged` · full text: [CLAUDE.md](../../../../CLAUDE.md)

> cmd/api/main.go     wires merchant, payment, webhook, grpcapi (+ merchant interceptor), httpapi
> cmd/worker/main.go  wires payment, provider client, worker loop
>
> — `sad.md §5, internal decomposition, verbatim` · full text: [sad.md](../sad.md)

> | worker | `PAYFLOW_PROVIDER_URL` | required (compose: `http://mockprovider:8081`) | base URL for charge requests |
> | worker | `PAYFLOW_PROVIDER_TIMEOUT` | `2s` | a delivery attempt with no reply by then counts as "no reply in time" |
> | worker | `PAYFLOW_WORKER_POLL_INTERVAL` | `200ms` | how often the worker looks for a due charge job (first delivery ≤ 1 s) |
> | worker | `PAYFLOW_WORKER_RETRY_DELAY` | `2s` | fixed delay between deliveries of the same charge request |
>
> — `sad.md §7, New configuration, verbatim` · full text: [sad.md](../sad.md)

> The worker has written its structured `worker ready` log entry (emitted after its first successful database round-trip). [...] the worker's pool must stay larger than its number of concurrent loops.
>
> — `sad.md §7, Readiness + Scaling, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read [sad.md](../sad.md) §7 in full and follow it. Do not guess.

## Data delta

No DB changes.

## API contract

Internal — no API surface. (Mounts T7/T8 gRPC and T10 HTTP routes; ports unchanged: gRPC `:9090`, HTTP `:8080`.)

## Acceptance criteria

### AC-01 — happy path

> **Given** a recognised merchant sends an amount above zero in a supported currency with an order id
> **When** the merchant creates the payment
> **Then** the system records a new payment in status processing, returns its payment id and status at once, and schedules exactly one pending charge request for it
>
> — `spec.md §5, AC-01, verbatim` · full text: [spec.md](../spec.md)

### AC-09 — cross-context

> **Given** a processing payment whose charge request the provider accepted
> **When** the provider notifies a successful charge for that payment id
> **Then** the payment becomes succeeded, the provider's notification is acknowledged only after that status is recorded, and the merchant's next read shows succeeded — within 5 seconds of the merchant's create being acknowledged, on every run
>
> — `spec.md §5, AC-09, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing `config_test.go` cases first: worker keys, defaults, durations parsed and > 0, missing `PAYFLOW_PROVIDER_URL` fails fast.
- [ ] `internal/config/config.go` — `Worker.ProviderURL`, `ProviderTimeout`, `PollInterval`, `RetryDelay`.
- [ ] `cmd/api/main.go` — merchant repo → interceptor; payment repo/service; webhook service; `grpcapi.NewServer(...)`; `httpapi.NewRouter(...)`.
- [ ] `cmd/worker/main.go` — pool ping → log `worker ready`; provider client; `worker.Run(ctx)` until SIGTERM.

## Edge cases

| Case | Behaviour |
|---|---|
| `PAYFLOW_WORKER_RETRY_DELAY=0s` or garbage | Start-up fails with a named problem |
| DB unreachable at worker start | No `worker ready` log; exits with error |
| SIGTERM during an attempt | Loop stops; in-flight tx rolls back, job stays due |

## Definition of Done

- [ ] `make build`, `make test` green; config tests cover every new key.
- [ ] every Hard Rule inlined above still holds (constructor injection only, no globals)
- [ ] lint + vet clean
