---
id: T7
title: "Implement the CreatePayment RPC with INVALID_PAYMENT field violations and TRY_AGAIN"
layer: "ports"
deps: ["T4", "T6"]
blocks: ["T16"]
acs: ["AC-01", "AC-02", "AC-03", "AC-04", "AC-04b", "AC-15"]
files_hint: ["internal/grpcapi/server.go", "internal/grpcapi/errors.go", "internal/grpcapi/create_payment_test.go"]
owner: "Ksym Owly"
estimate: "M"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T7 — Implement the CreatePayment RPC with INVALID_PAYMENT field violations and TRY_AGAIN

## Place in the sequence

- **Blocked by:** T4 — Payment Create and Get, T6 — Proto + merchant interceptor · **Blocks:** T16 — api and worker wiring · **Wave:** 4.
- **Lane:** shares `internal/grpcapi/server.go` and `errors.go` with T6 and T8 — serialized.

## Why (user story)

> **As a** Merchant
> **I want** to ask PayFlow to collect an amount in a supported currency for one of my orders
> **So that** I get a payment id and know the charge is under way without waiting for the provider
>
> — `spec.md §4, US-01, verbatim` · full text: [spec.md](../spec.md)

This task exposes payment creation over gRPC and owns the domain-error → gRPC-status translation for create.

## Inlined context

> Invalid input → `INVALID_ARGUMENT`, reason `INVALID_PAYMENT`, plus `google.rpc.BadRequest` with one field violation per invalid field (AC-04b). [...] Payment and charge job could not be recorded → `UNAVAILABLE`, reason `TRY_AGAIN` (AC-15). Anything else → `INTERNAL`. Reasons are contract: later steps may add reasons, never rename or repurpose one.
>
> — `sad.md §8, Error handling, abridged` · full text: [sad.md](../sad.md)

> Every merchant-facing query is filtered by the merchant id taken from the request context, never from the message.
>
> — `sad.md §8, Authorization / tenant scoping, abridged` · full text: [sad.md](../sad.md)

> **Hard rule:** Only `internal/grpcapi` translates [domain sentinels], via `errors.Is`, into gRPC status codes plus `google.rpc.ErrorInfo` with a stable `reason`.
>
> — `CLAUDE.md §Errors (ADR-0004), abridged` · full text: [CLAUDE.md](../../../../CLAUDE.md)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([sad.md](../sad.md) · [payment_service.proto](../contracts/payflow/v1/payment_service.proto) · [api-sync-report.md](../contracts/api-sync-report.md)) and follow it. Do not guess.

## Data delta

No DB changes. (Writes go through `payment.Service.Create` from T4.)

## API contract

- `rpc CreatePayment(CreatePaymentRequest) returns (CreatePaymentResponse)` — request `amount int64`, `currency string`, `order_id string`; response `payment { id, status = PAYMENT_STATUS_PROCESSING, amount, currency, order_id }`. Not idempotent in this step.
- Errors (ErrorInfo domain `"payflow"`):
  - `INVALID_ARGUMENT` / `INVALID_PAYMENT` + `google.rpc.BadRequest`, field paths and descriptions: `amount` "amount must be a whole number of minor units from 1 to 99999999999"; `currency` "currency must be one of UAH, USD, EUR"; `order_id` "order id is required and may be at most 64 characters".
  - `UNAVAILABLE` / `TRY_AGAIN` — payment and charge request could not be recorded together; nothing created.
  - `UNAUTHENTICATED` / `MERCHANT_UNKNOWN` — from the T6 interceptor.
  - `INTERNAL` — anything else.

— `contracts/payflow/v1/payment_service.proto, CreatePayment + error table, abridged` · full text: [payment_service.proto](../contracts/payflow/v1/payment_service.proto)

## Acceptance criteria

### AC-01 — happy path

> **Given** a recognised merchant sends an amount above zero in a supported currency with an order id
> **When** the merchant creates the payment
> **Then** the system records a new payment in status processing, returns its payment id and status at once, and schedules exactly one pending charge request for it
>
> — `spec.md §5, AC-01, verbatim` · full text: [spec.md](../spec.md)

### AC-02 — error

> **Given** a recognised merchant
> **When** it creates a payment whose amount, a whole number of minor units, is zero, negative or above 99 999 999 999
> **Then** nothing is created and the merchant is told the amount must be a whole number of minor units from 1 to 99 999 999 999
>
> — `spec.md §5, AC-02, verbatim` · full text: [spec.md](../spec.md)

### AC-03 — error

> **Given** a recognised merchant
> **When** it creates a payment in a currency outside the supported set, which is exactly UAH, USD or EUR in upper case (so "uah" is outside it)
> **Then** nothing is created and the merchant is told the currency must be one of the supported currencies, which are named
>
> — `spec.md §5, AC-03, verbatim` · full text: [spec.md](../spec.md)

### AC-04 — error

> **Given** a recognised merchant
> **When** it creates a payment with an order id that is empty, made only of whitespace, or longer than 64 characters (counted as Unicode characters, not bytes)
> **Then** nothing is created and the merchant is told the order id is required and may be at most 64 characters; an accepted order id is stored exactly as sent
>
> — `spec.md §5, AC-04, verbatim` · full text: [spec.md](../spec.md)

### AC-04b — error

> **Given** a recognised merchant
> **When** it creates a payment in which more than one field is invalid
> **Then** nothing is created and the merchant is told about every invalid field in one answer, not only the first
>
> — `spec.md §5, AC-04b, verbatim` · full text: [spec.md](../spec.md)

### AC-15 — domain invariant

> **Given** a recognised merchant creates a valid payment
> **When** the system cannot also record the payment's pending charge request
> **Then** no payment is created and the merchant is told to try again — a payment never exists without its charge request
>
> — `spec.md §5, AC-15, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing tests first: `internal/grpcapi/create_payment_test.go` — bufconn server with a fake payment service (unit) for every error mapping; one integration test (`//go:build integration`) against `testutil.NewPostgres` for AC-01 and the stored-exactly-as-sent order id.
- [ ] `internal/grpcapi/errors.go` — one `toStatus(err)` with `errors.Is` cases: `payment.ErrInvalid` → BadRequest from the violation list; TRY_AGAIN sentinel; `merchant.ErrUnknownMerchant`; default `INTERNAL` (no internal error text leaked).
- [ ] `internal/grpcapi/server.go` — `CreatePayment` reads the merchant id from context (T6 accessor), calls the consumer-declared `payment` interface, maps the domain `Payment`/`Status` to proto.

## Edge cases

| Case | Behaviour |
|---|---|
| All three fields invalid | One `INVALID_ARGUMENT`, BadRequest with 3 violations (AC-04b) |
| `currency = "uah"` | Violation on `currency` naming UAH, USD, EUR |
| Service returns the TRY_AGAIN sentinel | `UNAVAILABLE` / `TRY_AGAIN`; payments count unchanged |
| Unexpected error | `INTERNAL`, generic message |
| Same request sent twice | Two payments (idempotency is step 4) |

## Definition of Done

- [ ] Handler returns the spec'd outcome for AC-01, AC-02, AC-03, AC-04, AC-04b, AC-15 (unit + integration tests green).
- [ ] ErrorInfo reasons are exactly `INVALID_PAYMENT`, `TRY_AGAIN`; descriptions match the proto comment verbatim.
- [ ] every Hard Rule inlined above still holds
- [ ] lint + vet clean
