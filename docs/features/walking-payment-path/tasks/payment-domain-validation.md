---
id: T3
title: "Define the payment domain types, five statuses, sentinels and all-violations validation"
layer: "domain"
deps: []
blocks: ["T4"]
acs: ["AC-02", "AC-03", "AC-04", "AC-04b"]
files_hint: ["internal/payment/payment.go", "internal/payment/payment_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T3 — Define the payment domain types, five statuses, sentinels and all-violations validation

## Place in the sequence

- **Blocked by:** — · **Blocks:** T4 — Payment create and merchant-scoped get · **Wave:** 1 (pure Go, no DB; parallel with T1, T11, T14).
- **Lane:** own lane (`internal/payment/payment.go`); T4/T5 later edit other files in the same package.

## Why (user story)

> **As a** Merchant
> **I want** to ask PayFlow to collect an amount in a supported currency for one of my orders
> **So that** I get a payment id and know the charge is under way without waiting for the provider
>
> — `spec.md §4, US-01, verbatim` · full text: [spec.md](../spec.md)

This task fixes the input rules and the status vocabulary every later step must not change.

## Inlined context

> `internal/payment` validates all fields and returns every violation at once. Amount is an `int64` count of minor units, 1 … 99 999 999 999. Currency is a plain string, exactly `UAH`, `USD` or `EUR` (ADR-0009). Order id must be non-empty, not only whitespace (`unicode.IsSpace`), at most 64 characters counted as Unicode code points (`utf8.RuneCountInString`, the same count as PostgreSQL's `char_length`), and is stored exactly as sent. CHECK constraints mirror each rule, and status is limited to the five values.
>
> — `sad.md §8, Validation, verbatim` · full text: [sad.md](../sad.md)

> ├── payment/       payment.go    Payment, Status (5 values), field validation collecting every violation,
> │                                sentinels (ErrNotFound, ErrInvalid, ErrAlreadyFinal, …)
>
> — `sad.md §5, internal decomposition, verbatim` · full text: [sad.md](../sad.md)

> Field violations use these `field` paths and descriptions:
>   amount   "amount must be a whole number of minor units from 1 to 99999999999"  (AC-02)
>   currency "currency must be one of UAH, USD, EUR"                                (AC-03)
>   order_id "order id is required and may be at most 64 characters"               (AC-04)
>
> — `contracts/payflow/v1/payment_service.proto, CreatePayment comment, verbatim` · full text: [payment_service.proto](../contracts/payflow/v1/payment_service.proto)

> | `merchant.ErrUnknownMerchant` | `UNAUTHENTICATED` | `MERCHANT_UNKNOWN` |
> | `payment.ErrInvalid` | `INVALID_ARGUMENT` | `INVALID_PAYMENT` |
> | `payment.ErrNotFound` | `NOT_FOUND` | `PAYMENT_NOT_FOUND` |
> The sentinel behind `TRY_AGAIN` is not named in SAD §5 (it shows `…`), so `implement` names it. `ErrAlreadyFinal` never reaches gRPC; it stays on the notification path.
>
> — `contracts/api-sync-report.md §2 Sentinel mapping, abridged` · full text: [api-sync-report.md](../contracts/api-sync-report.md)

> **Payment status** — processing, succeeded, declined, failed or unknown. All five are part of the contract from this step; only step 7 produces unknown. **Final status** — succeeded, declined or failed; once reached it never changes. Not unknown.
>
> — `sad.md §12, Glossary, abridged` · full text: [sad.md](../sad.md)

> Domain packages export sentinel errors (`var ErrNotFound = errors.New(...)`) and wrap with `fmt.Errorf("...: %w", err)`.
>
> — `CLAUDE.md §Errors (ADR-0004), verbatim` · full text: [CLAUDE.md](../../../../CLAUDE.md)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([spec.md](../spec.md) · [sad.md](../sad.md) · [adr/0009](../adr/0009-accept-the-currency-as-a-plain-string-validated-against-the-supported-set.md)) and follow it. Do not guess.

## Data delta

No DB changes. (Go rules mirror `payments_amount_check`, `payments_currency_check`, `payments_order_id_check`, `payments_status_check`.)

## API contract

Internal — no API surface. (The violation `field` paths and descriptions above are consumed by T7 to build `google.rpc.BadRequest`.)

## Acceptance criteria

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

## Checklist

- [ ] Table-driven failing tests first in `internal/payment/payment_test.go` (no Docker).
- [ ] `internal/payment/payment.go`: `Status` with the five values (`processing`, `succeeded`, `declined`, `failed`, `unknown`) + `IsFinal()`; `Payment` (id, merchant id, amount, currency, order id, status, provider reference).
- [ ] `NewPayment`/`Validate` input type (`Amount int64`, `Currency string`, `OrderID string`) returning **all** violations: a `ValidationError` (list of `{Field, Description}`) that `errors.Is(err, ErrInvalid)`.
- [ ] Sentinels: `ErrInvalid`, `ErrNotFound`, `ErrAlreadyFinal`, and the TRY_AGAIN sentinel (name it, e.g. `ErrTryAgain`).
- [ ] Order id kept byte-for-byte (no trim, no normalisation).

## Edge cases

| Case | Behaviour |
|---|---|
| amount `0`, `-1`, `100000000000` | violation on `amount`; `1` and `99999999999` valid |
| currency `"uah"`, `""`, `"GBP"` | violation on `currency` naming UAH, USD, EUR |
| order id `""`, `"   "`, `" \t"` (all `unicode.IsSpace`) | violation on `order_id` |
| order id of 64 Cyrillic runes (128 bytes) | valid; 65 runes → violation |
| order id `"  a  "` | valid, stored exactly as sent |
| amount, currency and order id all invalid | three violations in one error, in field order |

## Definition of Done

- [ ] Table-driven unit tests for AC-02, AC-03, AC-04, AC-04b and every Edge-cases row pass under `make test` (no Docker).
- [ ] Violation descriptions match the proto comment strings exactly.
- [ ] every Hard Rule inlined above still holds (sentinels wrapped with `%w`; no gRPC imports in `internal/payment`)
- [ ] lint + vet clean
