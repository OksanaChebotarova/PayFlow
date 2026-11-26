---
id: T12
title: "Write the worker's jobs SQL: claim with SKIP LOCKED, reschedule after the fixed delay, close"
layer: "infra"
deps: ["T2"]
blocks: ["T13"]
acs: ["AC-13", "AC-18"]
files_hint: ["internal/worker/repository.go", "internal/worker/repository_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T12 — Write the worker's jobs SQL: claim with SKIP LOCKED, reschedule after the fixed delay, close

## Place in the sequence

- **Blocked by:** T2 — Seed fixture and testutil helpers · **Blocks:** T13 — Worker delivery loop · **Wave:** 3 (parallel with T4, T6).
- **Lane:** `internal/worker/` package shared with T13 (different files) — serialized by the dependency.

## Why (user story)

> **As a** Merchant
> **I want** my payment to stay processing while the provider is unreachable and still complete once it is back
> **So that** a provider outage never loses my payment
>
> — `spec.md §4, US-05, verbatim` · full text: [spec.md](../spec.md)

This task gives the worker its queue primitives: a claim that holds the row lock, a reschedule on the DB clock, and the three closed states.

## Inlined context

> **Chosen:** Option 1 [short polling, row lock held across the provider call]. It is the smallest mechanism that meets the 1 s first-attempt target. A crash simply rolls the claim back, so the job becomes due again and the provider deduplicates the repeat.
>
> — `adr/0004 §Decision outcome, abridged` · full text: [ADR-0004](../adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md)

> `internal/worker` owns the claim, reschedule and close SQL on `jobs`. [...] Every change of a payment's status or provider reference goes through `internal/payment`'s repository functions only.
>
> — `sad.md §5, Who owns which table, abridged` · full text: [sad.md](../sad.md)

> **Time:** Database time is authoritative: [...] a job's next-attempt time [is] computed in SQL (`now()`; `clock_timestamp() + retry delay` for the next attempt), so a skewed worker clock cannot shift retries. **Transactions:** Worker = one transaction per attempt, holding the job row lock across the provider call.
>
> — `sad.md §8, Time / Transactions, abridged` · full text: [sad.md](../sad.md)

> - Claim: `SELECT … FROM jobs WHERE kind = 'charge' AND status = 'pending' AND next_attempt_at <= now() ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED` → `jobs_due_idx`.
> - Reschedule / close by id inside the claim transaction → `jobs_pkey`.
> - Worker's unlocked status read for the AC-18 pre-check → `payments_pkey`.
>
> — `data-model.md §jobs + §payments, Access patterns, abridged` · full text: [data-model.md](../data-model.md)

**Fallback:** insufficient or contradicted by the code → read [data-model.md](../data-model.md) · [sad.md](../sad.md) in full and follow it. Do not guess.

## Data delta

| Column | Type | Constraints | Change |
|---|---|---|---|
| `jobs.status` | text | CHECK `pending/delivered/skipped/refused` | `pending` → one of the closed three; closed never reopened |
| `jobs.attempts` | integer | `>= 0` | `+ 1` per delivery attempt (all classes) |
| `jobs.next_attempt_at` | timestamptz | NOT NULL | `clock_timestamp() + retry delay` on a retryable attempt (end of the attempt, DB clock) |
| `jobs.updated_at` | timestamptz | NOT NULL | `now()` on every UPDATE |
| `payments.status` | text | — | read-only, unlocked (AC-18 pre-check) |

— `data-model.md §jobs, abridged` · full text: [data-model.md](../data-model.md)

## API contract

Internal — no API surface.

## Acceptance criteria

### AC-13 — cross-context (queue side: same job, fixed delay)

> **Given** a processing payment whose charge request cannot get through to the provider, because the connection fails, the provider reports an internal failure of its own, or no reply comes back in time
> **When** this lasts for at least three retry intervals and the provider then becomes reachable again
> **Then** the payment stays processing the whole time. The same charge request is delivered again after each fixed delay; a retry is never a new charge request. The payment reaches succeeded once the provider is back, and the merchant never sees a failure caused by the outage
>
> — `spec.md §5, AC-13, verbatim` · full text: [spec.md](../spec.md)

### AC-18 — domain invariant (queue side: close as skipped)

> **Given** a payment already in a final status whose charge request has not reached the provider yet, or is waiting for a retry
> **When** the system comes to deliver that charge request
> **Then** it is not delivered, the charge request is closed, the payment keeps its final status, and the system writes a structured log entry saying why
>
> — `spec.md §5, AC-18, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing integration tests first (`internal/worker/repository_test.go`, `//go:build integration`, fixtures `InsertPayment` / `InsertChargeJob`).
- [ ] `ClaimDue(ctx, tx) (Job, paymentStatus, bool, error)` — the claim query + unlocked `SELECT status FROM payments WHERE id = $1`; returns the job (id, payment id, amount, currency, attempts) inside an open transaction owned by the caller.
- [ ] `Reschedule(ctx, tx, jobID, delay)` — `attempts = attempts + 1, next_attempt_at = clock_timestamp() + $delay, updated_at = now()`.
- [ ] `Close(ctx, tx, jobID, status)` — `status ∈ {delivered, skipped, refused}`, `attempts + 1` for delivered/refused (an attempt happened), unchanged for skipped.
- [ ] No writes to `payments` from this package.

## Edge cases

| Case | Behaviour |
|---|---|
| Two transactions claim concurrently, one due job | One gets it, the other gets none (SKIP LOCKED) |
| Job with `next_attempt_at` in the future | Not claimed |
| Claim tx rolled back (simulated crash) | Job still `pending`, due again, `attempts` unchanged |
| Closed job (`delivered`/`skipped`/`refused`) | Never claimed again |
| Payment `succeeded` with a pending job | Claim returns status `succeeded` so the caller can skip |

## Definition of Done

- [ ] Integration tests for each edge case pass under `make test-integration`; claim plan uses `jobs_due_idx` (optional `EXPLAIN` assertion).
- [ ] every Hard Rule inlined above still holds (DB clock for scheduling; no payment writes here)
- [ ] lint + vet clean
