---
id: T8
title: "Implement the GetPayment RPC with a byte-identical PAYMENT_NOT_FOUND answer"
layer: "ports"
deps: ["T4", "T6"]
blocks: ["T16"]
acs: ["AC-05", "AC-06", "AC-07", "AC-08"]
files_hint: ["internal/grpcapi/server.go", "internal/grpcapi/errors.go", "internal/grpcapi/get_payment_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T8 — Implement the GetPayment RPC with a byte-identical PAYMENT_NOT_FOUND answer

## Place in the sequence

- **Blocked by:** T4 — Payment Create and Get, T6 — Proto + merchant interceptor · **Blocks:** T16 — api and worker wiring · **Wave:** 4.
- **Lane:** shares `internal/grpcapi/server.go` and `errors.go` with T6 and T7 — serialized (runs after T7 in that lane).

## Why (user story)

> **As a** Merchant
> **I want** to read the current status of my payment by its id
> **So that** I learn the final outcome
>
> — `spec.md §4, US-02, verbatim` · full text: [spec.md](../spec.md)

This task exposes the merchant-scoped read and proves isolation: another merchant's payment is indistinguishable from none.

## Inlined context

> The status read is `processing` until a provider notification records a final status, then that final status (AC-07). The three "no such payment" answers, for a malformed id, an unknown id and another merchant's id, are byte-identical (§8, QG-5).
>
> — `sad.md §6, Flow 4 note, verbatim` · full text: [sad.md](../sad.md)

> Not found / foreign / malformed id → `NOT_FOUND`, reason `PAYMENT_NOT_FOUND`, identical text.
>
> — `sad.md §8, Error handling, abridged` · full text: [sad.md](../sad.md)

> **QG-5 How verify:** integration test with two pre-provisioned merchants comparing the three serialized error answers for equality, plus a row count before and after the refused requests.
>
> — `sad.md §10, QG-5, verbatim` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([sad.md](../sad.md) · [payment_service.proto](../contracts/payflow/v1/payment_service.proto)) and follow it. Do not guess.

## Data delta

No DB changes. (Reads via `payment.Service.Get` from T4: `WHERE id = $1 AND merchant_id = $2`.)

## API contract

- `rpc GetPayment(GetPaymentRequest{payment_id}) returns (GetPaymentResponse{payment})` — `Payment { id, status, amount, currency, order_id }`; status maps `processing/succeeded/declined/failed/unknown` → `PAYMENT_STATUS_*` (never `UNSPECIFIED`).
- `NOT_FOUND` / `PAYMENT_NOT_FOUND` for a malformed id, an unknown id or another merchant's payment — the three answers are byte-identical. A malformed id is never `INVALID_ARGUMENT`.

— `contracts/payflow/v1/payment_service.proto, GetPayment + PaymentStatus, abridged` · full text: [payment_service.proto](../contracts/payflow/v1/payment_service.proto)

## Acceptance criteria

### AC-05 — authorization (read side)

> **Given** a request that carries no merchant identifier, or one that matches no pre-provisioned merchant
> **When** it asks to create a payment or to read one
> **Then** the system refuses it, records nothing and reveals nothing about any payment
>
> — `spec.md §5, AC-05, verbatim` · full text: [spec.md](../spec.md)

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

## Checklist

- [ ] Failing integration test first (`internal/grpcapi/get_payment_test.go`, `//go:build integration`): bufconn server over a real DB with `MerchantA`/`MerchantB`; QG-5 — marshal the three `status.Status` protos and compare bytes; row counts before/after an unidentified create and read.
- [ ] `server.go` — `GetPayment` reads the merchant id from context, calls `payment.Service.Get`, maps to proto.
- [ ] `errors.go` — `payment.ErrNotFound` → `NOT_FOUND` / `PAYMENT_NOT_FOUND` with one fixed message constant.

## Edge cases

| Case | Behaviour |
|---|---|
| Malformed id `"x"` / `""` | `NOT_FOUND`, same bytes as an unknown id |
| Merchant B's payment read by A | `NOT_FOUND`, same bytes (AC-06) |
| Payment set to `declined` via fixture | status `PAYMENT_STATUS_DECLINED` with amount, currency, order id |
| No merchant metadata | `UNAUTHENTICATED` / `MERCHANT_UNKNOWN` from T6; nothing read |

## Definition of Done

- [ ] Handler returns the spec'd outcome for AC-05 (read), AC-06, AC-07, AC-08; QG-5 byte-equality test green under `make test-integration`.
- [ ] every Hard Rule inlined above still holds (merchant id from context only)
- [ ] lint + vet clean
