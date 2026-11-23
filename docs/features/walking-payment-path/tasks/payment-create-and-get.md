---
id: T4
title: "Implement payment Create (payment + charge job in one transaction) and merchant-scoped Get"
layer: "app"
deps: ["T2", "T3"]
blocks: ["T5", "T7", "T8"]
acs: ["AC-01", "AC-06", "AC-07", "AC-08", "AC-15"]
files_hint: ["internal/payment/service.go", "internal/payment/repository.go", "internal/payment/repository_test.go", "internal/payment/service_test.go"]
owner: "Ksym Owly"
estimate: "M"
context_budget: "M"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T4 — Implement payment Create (payment + charge job in one transaction) and merchant-scoped Get

## Place in the sequence

- **Blocked by:** T2 — Seed fixture and testutil helpers, T3 — Payment domain types and validation · **Blocks:** T5 — Payment outcome and acceptance writes, T7 — CreatePayment RPC, T8 — GetPayment RPC · **Wave:** 3.
- **Lane:** shares `internal/payment/service.go` and `repository.go` with T5 — serialized (T5 depends on this task).

## Why (user story)

> **As a** Merchant
> **I want** to ask PayFlow to collect an amount in a supported currency for one of my orders
> **So that** I get a payment id and know the charge is under way without waiting for the provider
>
> — `spec.md §4, US-01, verbatim` · full text: [spec.md](../spec.md)

> **As a** Merchant
> **I want** to read the current status of my payment by its id
> **So that** I learn the final outcome
>
> — `spec.md §4, US-02, verbatim` · full text: [spec.md](../spec.md)

This task delivers the domain service behind both merchant RPCs: create records the payment with its charge request atomically; get never leaks another merchant's payment.

## Inlined context

> The payment and its one charge request are inserted in one transaction, so a payment never exists without its charge request (AC-15). The charge request is a row in a generic `jobs` table, unique per kind and payment (ADR-0003).
>
> — `sad.md §4, strategic choice 1, abridged` · full text: [sad.md](../sad.md)

> `internal/payment` owns `payments` and inserts the charge job in the create transaction, because "a payment never exists without its charge request" (AC-15) is a payment rule.
>
> — `sad.md §5, Who owns which table, abridged` · full text: [sad.md](../sad.md)

> Every merchant-facing query is filtered by the merchant id taken from the request context, never from the message. A payment of another merchant, a payment that does not exist and a malformed payment id all get the identical not-found answer (AC-06, AC-08).
>
> — `sad.md §8, Authorization / tenant scoping, abridged` · full text: [sad.md](../sad.md)

> Create = one `postgres.WithTx` (payment + charge job). [...] **Time:** `created_at`, `updated_at` and a job's next-attempt time are computed in SQL (`now()` ...). **ID strategy:** UUIDv7 generated in Go (`uuid.NewV7()`) for payments and jobs.
>
> — `sad.md §8, Transactions / Time / ID strategy, abridged` · full text: [sad.md](../sad.md)

> - Merchant read by id: `WHERE id = $1 AND merchant_id = $2` (Flow 4, AC-06/07/08) → `payments_pkey`. The merchant predicate is a filter on the single PK row, so a foreign payment and a missing one take the same path.
>
> — `data-model.md §payments, Access patterns, verbatim` · full text: [data-model.md](../data-model.md)

> `CreatePayment` writes `payments` + `jobs` in one transaction. `GetPayment` reads `payments` by id and merchant id.
>
> — `contracts/api-sync-report.md §1, abridged` · full text: [api-sync-report.md](../contracts/api-sync-report.md)

> Log event: payment created (fields `payment_id`, `merchant_id`; amount, currency and order id are logged too, on create).
>
> — `sad.md §7 Monitoring + §8 Logging, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([sad.md](../sad.md) · [data-model.md](../data-model.md) · [ADR-0003](../adr/0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment.md)) and follow it. Do not guess.

## Data delta

| Table | Columns | Change |
|---|---|---|
| `payments` | INSERT `id` (UUIDv7), `merchant_id`, `amount`, `currency`, `order_id`, `status = 'processing'`; SELECT by `id AND merchant_id` | written / read |
| `jobs` | INSERT `id` (UUIDv7), `kind = 'charge'`, `payment_id`, `status = 'pending'` (`attempts`, `next_attempt_at` take their defaults) | written |

— `data-model.md §payments, §jobs, abridged` · full text: [data-model.md](../data-model.md)

## API contract

Internal — no API surface. (T7/T8 expose `Create`/`Get` as `CreatePayment`/`GetPayment`.)

## Acceptance criteria

### AC-01 — happy path

> **Given** a recognised merchant sends an amount above zero in a supported currency with an order id
> **When** the merchant creates the payment
> **Then** the system records a new payment in status processing, returns its payment id and status at once, and schedules exactly one pending charge request for it
>
> — `spec.md §5, AC-01, verbatim` · full text: [spec.md](../spec.md)

### AC-06 — authorization

> **Given** merchant A and a payment that belongs to merchant B
> **When** merchant A reads that payment by its id
> **Then** merchant A gets exactly the same answer as for a payment that does not exist — the other merchant's payment is never revealed
>
> — `spec.md §5, AC-06, verbatim` · full text: [spec.md](../spec.md)

### AC-07 — happy path

> **Given** a merchant's own payment
> **When** the merchant reads it by its id
> **Then** it sees the payment's status, amount, currency and order id: processing while the charge is under way, and the final status once one is reached
>
> — `spec.md §5, AC-07, verbatim` · full text: [spec.md](../spec.md)

### AC-08 — error

> **Given** a recognised merchant
> **When** it reads a payment by an id that is malformed or matches no payment
> **Then** the merchant is told no such payment exists
>
> — `spec.md §5, AC-08, verbatim` · full text: [spec.md](../spec.md)

### AC-15 — domain invariant

> **Given** a recognised merchant creates a valid payment
> **When** the system cannot also record the payment's pending charge request
> **Then** no payment is created and the merchant is told to try again — a payment never exists without its charge request
>
> — `spec.md §5, AC-15, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing integration tests first (`internal/payment/repository_test.go`, `//go:build integration`, `testutil.NewPostgres`).
- [ ] `repository.go`: `Create(ctx, tx-capable pool, Payment)` — one `postgres.WithTx`: INSERT payment, INSERT charge job; `Get(ctx, id, merchantID)` — `WHERE id = $1 AND merchant_id = $2`, no rows → `ErrNotFound`.
- [ ] `service.go`: `Create(ctx, merchantID, input)` — validate (T3) → UUIDv7 ids → repository; any failure of the transaction → wrap the TRY_AGAIN sentinel; log `payment created`. `Get(ctx, merchantID, rawID string)` — malformed id → `ErrNotFound` without touching the DB.
- [ ] The merchant id is a parameter from the caller (context), never a field of the input.

## Edge cases

| Case | Behaviour |
|---|---|
| Job insert fails inside the create transaction (test: make the INSERT fail, e.g. revoke INSERT on `jobs` or inject a failing tx step) | Rollback; `payments` row count unchanged; error `errors.Is` the TRY_AGAIN sentinel (AC-15) |
| Merchant A gets merchant B's payment id | `ErrNotFound`, same error value/text as an unknown id (AC-06) |
| `Get` with `"not-a-uuid"` | `ErrNotFound`, no DB query (AC-08) |
| Invalid input | `ErrInvalid` with every violation; nothing inserted |
| Payment later turned final (fixture override) | `Get` returns that final status (AC-07) |

## Definition of Done

- [ ] Integration tests for each AC above and each edge case pass under `make test-integration`; create leaves exactly one `pending` `charge` job per payment.
- [ ] Unit tests (fake repository) cover the malformed-id and validation short-circuits under `make test`.
- [ ] every Hard Rule inlined above still holds (merchant scoping on every query; one `WithTx` for create)
- [ ] lint + vet clean
