---
id: T5
title: "Add the conditional final-outcome update and the set-if-empty provider-reference update"
layer: "infra"
deps: ["T4"]
blocks: ["T9", "T13"]
acs: ["AC-10", "AC-12", "AC-12b", "AC-14", "AC-16"]
files_hint: ["internal/payment/service.go", "internal/payment/repository.go", "internal/payment/outcome_test.go"]
owner: "Ksym Owly"
estimate: "M"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T5 — Add the conditional final-outcome update and the set-if-empty provider-reference update

## Place in the sequence

- **Blocked by:** T4 — Payment Create and Get · **Blocks:** T9 — Webhook notification handling, T13 — Worker delivery loop · **Wave:** 4.
- **Lane:** shares `internal/payment/service.go` and `repository.go` with T4 — serialized after it.

## Why (user story)

> **As a** Merchant
> **I want** a notification about an unknown payment, or about a payment that already has a final status, to change nothing and leave a recorded reason
> **So that** the answer I already got stays the answer
>
> — `spec.md §4, US-04, verbatim` · full text: [spec.md](../spec.md)

This task builds the only two functions allowed to write `payments.status` and `payments.provider_reference`, so "first final wins" and "reference set once" hold no matter who calls.

## Inlined context

> **Chosen:** Option 1 [one conditional update guarded by `processing`]. PostgreSQL decides the race inside one statement, with no window between read and write. The rule lives in the database, as repo ADR-0003 asks.
>
> — `adr/0005 §Decision outcome, abridged` · full text: [ADR-0005](../adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md)

> **Status transitions:** A final status is applied only by the payment repository's conditional update guarded by `processing`; the provider reference only by its "set if empty" update. No other code writes these columns. [...] Applying an outcome = one statement, no explicit transaction.
>
> — `sad.md §8, Status transitions / Transactions, abridged` · full text: [sad.md](../sad.md)

> - Apply an outcome: `UPDATE … SET status = $2, updated_at = now() WHERE id = $1 AND status = 'processing'` → `payments_pkey`.
> - Zero-row follow-up read of status by id (AC-11 vs AC-12) → `payments_pkey`.
> - Record acceptance: `UPDATE … SET provider_reference = $2, updated_at = now() WHERE id = $1 AND provider_reference IS NULL`. Zero rows means already set; a different value is logged as a conflict (AC-10, AC-14).
>
> — `data-model.md §payments, Access patterns + provider_reference notes, abridged` · full text: [data-model.md](../data-model.md)

> **Hard rule:** R4 — A status `UPDATE` written without the `processing` predicate would bypass "first final wins" (QG-1). Mitigation: status and provider reference are written only by the payment repository's dedicated functions (§8); concurrency integration test (QG-1).
>
> — `sad.md §11, R4, abridged` · full text: [sad.md](../sad.md)

> **How verify (QG-1):** (a) N goroutines apply different final outcomes to one payment at once and exactly one update reports a changed row, while the stored status equals that one. (b) The acceptance is recorded after a succeeded notification and the status stays succeeded. (c) A notification for a final payment leaves the row byte-identical.
>
> — `sad.md §10, QG-1, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([sad.md](../sad.md) · [data-model.md](../data-model.md) · [ADR-0005](../adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md) · [ADR-0006](../adr/0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key.md)) and follow it. Do not guess.

## Data delta

| Column | Type | Constraints | Change |
|---|---|---|---|
| `payments.status` | text | CHECK five values | written only by `WHERE id = $1 AND status = 'processing'` |
| `payments.provider_reference` | text NULL | CHECK `IS NULL OR <> ''` | written only by `WHERE id = $1 AND provider_reference IS NULL` |
| `payments.updated_at` | timestamptz | NOT NULL | set to `now()` by both UPDATEs |

— `data-model.md §payments, abridged` · full text: [data-model.md](../data-model.md)

## API contract

Internal — no API surface.

## Acceptance criteria

### AC-10 — cross-context

> **Given** a processing payment whose charge request has reached the provider, but whose provider acceptance PayFlow has not recorded yet
> **When** the provider's success notification for that payment id arrives first
> **Then** the payment still becomes succeeded, and recording the acceptance afterwards stores the provider reference and leaves the status succeeded — the notification never sets the provider reference
>
> — `spec.md §5, AC-10, verbatim` · full text: [spec.md](../spec.md)

### AC-12 — domain invariant

> **Given** a payment already in a final status
> **When** a provider notification for it arrives again, with the same or a different outcome
> **Then** it is acknowledged, the payment keeps its final status, and the system writes a structured log entry saying the notification was ignored because the payment is already final, with the payment id
>
> — `spec.md §5, AC-12, verbatim` · full text: [spec.md](../spec.md)

### AC-12b — domain invariant

> **Given** a processing payment
> **When** two final outcomes for it arrive at the same time (two notifications, possibly with different outcomes), or a notification arrives while PayFlow is recording the provider's acceptance
> **Then** exactly one final outcome is applied, the first one recorded; the other notification goes down the AC-12 path, and recording the acceptance never changes the status
>
> — `spec.md §5, AC-12b, verbatim` · full text: [spec.md](../spec.md)

### AC-14 — domain invariant (PayFlow side: one reference, never replaced)

> **Given** a processing payment whose charge request the provider has already accepted
> **When** the charge request for that payment is delivered to the provider again, for whatever reason
> **Then** the provider takes the money at most once for that payment and answers the repeat with the original acceptance and provider reference. PayFlow treats that answer as an ordinary acceptance. The payment never holds more than one provider reference, and a different reference never replaces the first one recorded (the conflict is logged)
>
> — `spec.md §5, AC-14, verbatim` · full text: [spec.md](../spec.md)

### AC-16 — cross-context

> **Given** a processing payment
> **When** the provider notifies that the charge for that payment id was declined, or that it failed
> **Then** the notification is acknowledged, the payment takes that final status (declined or failed), and the merchant's next read shows it
>
> — `spec.md §5, AC-16, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing integration tests first (`internal/payment/outcome_test.go`, `//go:build integration`), QG-1 (a)–(c) included.
- [ ] `repository.go` `applyOutcome(id, status)` — the single conditional UPDATE; on 0 rows, read status by id → result `Applied` / `NotFound` / `AlreadyFinal` (with the current status).
- [ ] `repository.go` `setProviderReference(id, ref)` — the set-if-empty UPDATE; on 0 rows read the stored reference → `Stored` / `SameAlready` / `Conflict(existing)` / `NotFound`.
- [ ] `service.go` `ApplyOutcome(ctx, paymentID, outcome)` (outcome ∈ succeeded/declined/failed only) and `RecordAcceptance(ctx, paymentID, ref)`; log `provider-reference conflict` with `payment_id`, both references; never touches status.
- [ ] Nothing else in the repo writes `status` / `provider_reference` (grep check in review).

## Edge cases

| Case | Behaviour |
|---|---|
| 10 goroutines apply mixed outcomes at once | Exactly one reports `Applied`; stored status = that outcome; the rest `AlreadyFinal` |
| `RecordAcceptance` after `ApplyOutcome(succeeded)` | Reference stored, status stays `succeeded` (AC-10) |
| `RecordAcceptance` with a different reference when one is stored | First kept; `Conflict` returned; conflict logged (AC-14) |
| `ApplyOutcome` on a final payment | `AlreadyFinal`; row byte-identical incl. `updated_at` |
| `ApplyOutcome` on an unknown id | `NotFound`; nothing written |
| Outcome `processing` or `unknown` passed in | Rejected before SQL (not a provider outcome) |

## Definition of Done

- [ ] QG-1 (a), (b), (c) integration tests and every edge case pass under `make test-integration`.
- [ ] every Hard Rule inlined above still holds (no status UPDATE without the `processing` predicate; no stored procedure/trigger)
- [ ] lint + vet clean
