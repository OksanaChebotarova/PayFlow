---
id: T13
title: "Build the worker loop: skip final payments, deliver, record acceptance, retry after the fixed delay"
layer: "app"
deps: ["T5", "T11", "T12"]
blocks: ["T16"]
acs: ["AC-13", "AC-14", "AC-18"]
files_hint: ["internal/worker/worker.go", "internal/worker/worker_test.go"]
owner: "Ksym Owly"
estimate: "M"
context_budget: "M"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T13 — Build the worker loop: skip final payments, deliver, record acceptance, retry after the fixed delay

## Place in the sequence

- **Blocked by:** T5 — Payment outcome and acceptance writes, T11 — Provider HTTP client, T12 — Worker job-queue SQL · **Blocks:** T16 — api and worker wiring · **Wave:** 5 (parallel with T9).
- **Lane:** `internal/worker/` shared with T12 — serialized by the dependency.

## Why (user story)

> **As a** Merchant
> **I want** a repeated charge request for the same payment never to take money twice
> **So that** a lost provider reply never double-charges my customer
>
> — `spec.md §4, US-06, verbatim` · full text: [spec.md](../spec.md)

This task drives each charge job to a closed state without ever charging twice or losing a payment to an outage.

## Inlined context

> W->>DB: begin, claim one due charge job and read the payment status
> alt payment already final → close job as skipped, log why, no delivery
> else payment processing → deliver charge request keyed by payment id
>   alt connection fails, provider internal failure, or no reply within the provider timeout → count the attempt, next attempt in 2 s, payment stays processing
>   else provider refuses the request as invalid → close job as refused, log, payment stays processing until step 7
>   else accepted, first time or a repeat answered with the original reference → store provider reference if none, log a conflict if it differs, close job as delivered
> W->>DB: commit, which releases the job row lock
>
> — `sad.md §6, Critical flow 2, abridged` · full text: [sad.md](../sad.md)

> The same charge job is retried after each fixed delay; a retry is never a new charge request. The payment row is read without a lock, so a notification can apply an outcome while a delivery is in flight. If the worker dies mid-call, the transaction rolls back and the job is due again, and the mock answers the repeat with its first acceptance.
>
> — `sad.md §6, after the classification table, verbatim` · full text: [sad.md](../sad.md)

> Logs: charge attempt with `job_id`, attempt number and class (retryable / refused / accepted); acceptance recorded; provider-reference conflict; charge job skipped because the payment is final. [...] Amount, currency and order id are logged too, on create and on delivery attempts.
>
> — `sad.md §7 Monitoring + §8 Logging, abridged` · full text: [sad.md](../sad.md)

> `PAYFLOW_WORKER_POLL_INTERVAL` `200ms` — how often the worker looks for a due charge job (first delivery ≤ 1 s); `PAYFLOW_WORKER_RETRY_DELAY` `2s` — fixed delay between deliveries of the same charge request.
>
> — `sad.md §7, New configuration, abridged` · full text: [sad.md](../sad.md)

> **Hard rule:** R8 — Retries have no cap [...] step 8 adds capped back-off. R7 — one pool connection per in-flight attempt; pool larger than the number of worker loops.
>
> — `sad.md §11, R7–R8, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read [sad.md](../sad.md) · [ADR-0004](../adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md) · [ADR-0006](../adr/0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key.md) in full and follow it. Do not guess.

## Data delta

No DB changes. (Uses T12's claim/reschedule/close and T5's `RecordAcceptance`; the reference write runs inside the claim transaction or right before its commit — see Checklist.)

## API contract

Internal — no API surface. (Calls `createCharge` via T11's client.)

## Acceptance criteria

### AC-13 — cross-context

> **Given** a processing payment whose charge request cannot get through to the provider, because the connection fails, the provider reports an internal failure of its own, or no reply comes back in time
> **When** this lasts for at least three retry intervals and the provider then becomes reachable again
> **Then** the payment stays processing the whole time. The same charge request is delivered again after each fixed delay; a retry is never a new charge request. The payment reaches succeeded once the provider is back, and the merchant never sees a failure caused by the outage
>
> — `spec.md §5, AC-13, verbatim` · full text: [spec.md](../spec.md)

### AC-14 — domain invariant

> **Given** a processing payment whose charge request the provider has already accepted
> **When** the charge request for that payment is delivered to the provider again, for whatever reason
> **Then** the provider takes the money at most once for that payment and answers the repeat with the original acceptance and provider reference. PayFlow treats that answer as an ordinary acceptance. The payment never holds more than one provider reference, and a different reference never replaces the first one recorded (the conflict is logged)
>
> — `spec.md §5, AC-14, verbatim` · full text: [spec.md](../spec.md)

### AC-18 — domain invariant

> **Given** a payment already in a final status whose charge request has not reached the provider yet, or is waiting for a retry
> **When** the system comes to deliver that charge request
> **Then** it is not delivered, the charge request is closed, the payment keeps its final status, and the system writes a structured log entry saying why
>
> — `spec.md §5, AC-18, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing tests first: unit tests with fakes (`Charger`, queue, acceptance recorder) for each branch; integration test (`//go:build integration`) with a real DB + `httptest` provider (QG-1 (d): final payment's job closed as skipped, provider saw 0 requests).
- [ ] `internal/worker/worker.go` — `Worker{PollInterval, RetryDelay}`, `Run(ctx)`: tick → `RunOnce` until no due job; `RunOnce` = begin tx → claim → final? close skipped + log : `Charger.Charge` → by class: reschedule / close refused / `RecordAcceptance` + close delivered → commit.
- [ ] Consumer-declared interfaces: `Charger` (T11), `AcceptanceRecorder` (T5). Make `RecordAcceptance` usable with the claim tx or run it before commit so a crash before commit leaves the job due (repeat is safe per ADR-0006).
- [ ] Logs per attempt: `job_id`, `payment_id`, `attempt`, `class`, `provider_reference` when known.

## Edge cases

| Case | Behaviour |
|---|---|
| Payment final before first delivery | Job `skipped`, no HTTP call, log reason (AC-18) |
| Payment turns final during a retry wait | Next claim skips it (AC-18) |
| Retryable ×3 then accepted | `attempts = 4`, same job id each time, status `processing` until the notification |
| Accepted with a different reference than stored | First kept, conflict logged, job `delivered` (AC-14) |
| Refused (4xx) | Job `refused`, logged, payment stays `processing` |
| Context cancelled mid-call | Tx rolled back, job due again |

## Definition of Done

- [ ] Unit + integration tests for each AC and edge case pass (`make test`, `make test-integration`).
- [ ] every Hard Rule inlined above still holds (no attempt cap; fixed delay from the DB clock; no direct status writes)
- [ ] lint + vet clean
