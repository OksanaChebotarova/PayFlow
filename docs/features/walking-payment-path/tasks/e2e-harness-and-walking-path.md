---
id: T18
title: "Add the e2e harness, make test-e2e + CI job, and the walking-path scenario with its timing checks"
layer: "tests"
deps: ["T17"]
blocks: ["T19", "T20"]
acs: ["AC-01", "AC-07", "AC-09"]
files_hint: ["test/e2e/harness_test.go", "test/e2e/walking_path_test.go", "Makefile", ".github/workflows/ci.yml", "CLAUDE.md", "docs/architecture-map.md"]
owner: "Ksym Owly"
estimate: "M"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T18 — Add the e2e harness, make test-e2e + CI job, and the walking-path scenario with its timing checks

## Place in the sequence

- **Blocked by:** T17 — Compose stack · **Blocks:** T19 — E2E outage and charge-once, T20 — E2E notification rules and latency · **Wave:** 9.
- **Lane:** own lane; T19/T20 add their own files in `test/e2e/` and reuse this harness.

## Why (user story)

> **As a** Merchant
> **I want** to read the current status of my payment by its id
> **So that** I learn the final outcome
>
> — `spec.md §4, US-02, verbatim` · full text: [spec.md](../spec.md)

This task delivers the green end-to-end check that proves the path exists, and the harness every later scenario uses.

## Inlined context

> **Chosen:** Option 1 [e2e against the docker compose stack]. The end-to-end check exercises exactly what the demo runs: the same compose file, images, Dockerfile, migration job and service wiring.
>
> — `adr/0008 §Decision outcome, abridged` · full text: [ADR-0008](../adr/0008-run-end-to-end-tests-against-the-docker-compose-stack.md)

> R5 — [...] whether end-to-end tests get their own build tag and make target (so `make test-integration` does not build images) is a `tasks`-stage choice (ADR-0008); if chosen, `docs/architecture-map.md` is updated with it.
>
> — `sad.md §11, R5, abridged` · full text: [sad.md](../sad.md)

**Breakdown decision (R5):** yes — e2e files carry `//go:build e2e`, run via a new `make test-e2e` (`go test -tags=e2e -count=1 ./test/e2e/...`) and a separate CI job; `make test-integration` stays image-free. `CLAUDE.md` Commands and `docs/architecture-map.md` gain the target.

> The suite starts a scenario only when the `migrate` and `seed` jobs have completed, the api's gRPC health check reports SERVING, the api and mock `/healthz` answer 200, and the worker has written its structured `worker ready` log entry.
>
> — `sad.md §7, Readiness before end-to-end scenarios, abridged` · full text: [sad.md](../sad.md)

> **QG-3 How verify:** the end-to-end test in CI compares the test's create-acknowledgement time with the mock's first-attempt arrival time and notification send time, and the time of the first read showing succeeded. NFR: first delivery attempt ≤ 1 s after create acknowledgement; mock success notification sent ≤ 1 s after acceptance; create → succeeded ≤ 5 s.
>
> — `sad.md §10, QG-3, abridged` · full text: [sad.md](../sad.md)

> **KPI check — no payment left behind.** At the end of every end-to-end run the suite counts the payments it created that are still processing, excluding those that scenarios deliberately leave processing (marked by a dedicated test merchant or order-id prefix chosen by `plan-tests`). The count must be 0.
>
> — `sad.md §10, KPI check, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read [sad.md](../sad.md) §7/§10 and [provider.openapi.yaml](../contracts/provider.openapi.yaml) in full and follow them. Do not guess.

## Data delta

No DB changes. (The harness may read `payments` over `127.0.0.1:5432` for the KPI count.)

## API contract

Internal — no API surface. Consumes `CreatePayment` / `GetPayment` (gRPC, `127.0.0.1:9090`, metadata `x-payflow-merchant-id`), `GET /control/payments/{id}` and `PUT /control/mode` on `127.0.0.1:8081`.

## Acceptance criteria

### AC-01 — happy path

> **Given** a recognised merchant sends an amount above zero in a supported currency with an order id
> **When** the merchant creates the payment
> **Then** the system records a new payment in status processing, returns its payment id and status at once, and schedules exactly one pending charge request for it
>
> — `spec.md §5, AC-01, verbatim` · full text: [spec.md](../spec.md)

### AC-07 — happy path

> **Given** a merchant's own payment
> **When** the merchant reads it by its id
> **Then** it sees the payment's status, amount, currency and order id: processing while the charge is under way, and the final status once one is reached
>
> — `spec.md §5, AC-07, verbatim` · full text: [spec.md](../spec.md)

### AC-09 — cross-context

> **Given** a processing payment whose charge request the provider accepted
> **When** the provider notifies a successful charge for that payment id
> **Then** the payment becomes succeeded, the provider's notification is acknowledged only after that status is recorded, and the merchant's next read shows succeeded — within 5 seconds of the merchant's create being acknowledged, on every run
>
> — `spec.md §5, AC-09, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] `test/e2e/harness_test.go` (`//go:build e2e`) — `TestMain`: `docker compose up --build -d` (or reuse a running stack via env), readiness wait (all four conditions), teardown; helpers: gRPC client with merchant metadata, mock control client, KPI counter run after all scenarios.
- [ ] `test/e2e/walking_path_test.go` — failing first: create → poll `GetPayment` every ~50 ms; assert first attempt ≤ 1 s after create ack, `notification_sent_at` ≤ 1 s after acceptance, `SUCCEEDED` ≤ 5 s, amount/currency/order id echoed, mock `charge_count == 1`.
- [ ] `Makefile` — `test-e2e` target; `.github/workflows/ci.yml` — separate `e2e` job.
- [ ] `CLAUDE.md` Commands table + `docs/architecture-map.md` — document `make test-e2e` and the `e2e` tag.

## Edge cases

| Case | Behaviour |
|---|---|
| Stack not ready in time | Suite fails with which readiness check timed out (not a scenario failure) |
| Scenario leaves a payment processing deliberately | Marked by the prefix/merchant `plan-tests` picks; excluded from the KPI count |
| Mock mode left non-default by a failed scenario | Harness resets to `notify` before each scenario |

## Definition of Done

- [ ] `make test-e2e` green locally and in CI; walking-path timing assertions hold; KPI count is 0.
- [ ] `make test-integration` no longer builds images (no `e2e` files without the tag).
- [ ] every Hard Rule inlined above still holds
- [ ] lint + vet clean
