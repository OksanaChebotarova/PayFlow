---
id: T9
title: "Build the webhook package: parse a provider notification, apply or ignore it with a logged reason"
layer: "app"
deps: ["T5"]
blocks: ["T10"]
acs: ["AC-09", "AC-11", "AC-12", "AC-16", "AC-17"]
files_hint: ["internal/webhook/"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T9 — Build the webhook package: parse a provider notification, apply or ignore it with a logged reason

## Place in the sequence

- **Blocked by:** T5 — Payment outcome and acceptance writes · **Blocks:** T10 — Provider-notification HTTP route · **Wave:** 5 (parallel with T13).
- **Lane:** own lane (`internal/webhook/`).

## Why (user story)

> **As a** Provider
> **I want** to notify PayFlow of a charge's outcome for a payment id and have every notification acknowledged once PayFlow has recorded its effect
> **So that** I stop delivering what PayFlow has and redeliver what it could not record, and the payment reflects the outcome
>
> — `spec.md §4, US-03, verbatim` · full text: [spec.md](../spec.md)

This task decides, transport-free, what each notification does: applied, or ignored with one of three logged reasons — or an error the transport turns into "not acknowledged".

## Inlined context

> ├── webhook/       webhook.go    provider notification parsing and validation
> │                  service.go    applies an outcome through payment, logs every ignored notification
>
> — `sad.md §5, internal decomposition, verbatim` · full text: [sad.md](../sad.md)

> alt payment id missing or malformed, or outcome not succeeded, declined or failed → acknowledged, log malformed notification ignored
> else well-formed → set status to the outcome where id matches and status is processing
>   alt database cannot record the effect → not acknowledged, payment unchanged
>   else one row updated → acknowledged after commit
>   else no row updated → read the payment status by id: no such payment → acknowledged, log notification for unknown payment ignored; already final → acknowledged, log notification for final payment ignored
>
> — `sad.md §6, Critical flow 3, abridged` · full text: [sad.md](../sad.md)

> Every ignored notification leaves one structured log entry with the payment id it named, when it named one. [...] The notification never sets the provider reference (AC-10).
>
> — `sad.md §6, Critical flow 3 notes, abridged` · full text: [sad.md](../sad.md)

> Logging: fields `payment_id`, `event`, `reason` [...] Every ignored notification [...] logs its reason (AC-11, AC-12, AC-17, AC-18). Events: notification applied; notification ignored with its reason (malformed / unknown payment / already final).
>
> — `sad.md §8 Logging + §7 Monitoring, abridged` · full text: [sad.md](../sad.md)

> Unknown extra fields are ignored, so step 6 can add fields (for example an event id) without breaking senders.
>
> — `contracts/openapi.yaml, receiveProviderNotification, abridged` · full text: [openapi.yaml](../contracts/openapi.yaml)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([sad.md](../sad.md) · [openapi.yaml](../contracts/openapi.yaml)) and follow it. Do not guess.

## Data delta

No DB changes. (Writes only through `payment.Service.ApplyOutcome` from T5.)

## API contract

Internal — no API surface. (Input shape it parses: `ProviderNotification { payment_id: uuid string, outcome: succeeded|declined|failed }`, extra fields ignored — `contracts/openapi.yaml, components.schemas, abridged`. T10 exposes it over HTTP.)

## Acceptance criteria

### AC-09 — cross-context

> **Given** a processing payment whose charge request the provider accepted
> **When** the provider notifies a successful charge for that payment id
> **Then** the payment becomes succeeded, the provider's notification is acknowledged only after that status is recorded, and the merchant's next read shows succeeded — within 5 seconds of the merchant's create being acknowledged, on every run
>
> — `spec.md §5, AC-09, verbatim` · full text: [spec.md](../spec.md)

### AC-11 — cross-context

> **Given** a provider notification naming a well-formed payment id that no payment has
> **When** the provider delivers that notification
> **Then** it is acknowledged, no payment changes, and the system writes a structured log entry saying a notification for an unknown payment was ignored, with the payment id it named
>
> — `spec.md §5, AC-11, verbatim` · full text: [spec.md](../spec.md)

### AC-12 — domain invariant

> **Given** a payment already in a final status
> **When** a provider notification for it arrives again, with the same or a different outcome
> **Then** it is acknowledged, the payment keeps its final status, and the system writes a structured log entry saying the notification was ignored because the payment is already final, with the payment id
>
> — `spec.md §5, AC-12, verbatim` · full text: [spec.md](../spec.md)

### AC-16 — cross-context

> **Given** a processing payment
> **When** the provider notifies that the charge for that payment id was declined, or that it failed
> **Then** the notification is acknowledged, the payment takes that final status (declined or failed), and the merchant's next read shows it
>
> — `spec.md §5, AC-16, verbatim` · full text: [spec.md](../spec.md)

### AC-17 — cross-context

> **Given** a provider notification that names no payment id, names one that is not a well-formed payment id, or carries an outcome other than succeeded, declined or failed
> **When** the provider delivers it
> **Then** it is acknowledged, no payment changes, and the system writes a structured log entry saying a malformed notification was ignored
>
> — `spec.md §5, AC-17, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Table-driven failing unit tests first (`internal/webhook/*_test.go`, fake `OutcomeApplier`, `slog` captured with a test handler).
- [ ] `webhook.go` — `Parse([]byte) (Notification, error)`: not JSON / no `payment_id` / not a UUID / outcome ∉ {succeeded, declined, failed} → `ErrMalformed`; extra fields ignored.
- [ ] `service.go` — `Handle(ctx, body) (Result, error)`: `Applied` | `IgnoredMalformed` | `IgnoredUnknownPayment` | `IgnoredAlreadyFinal`; a DB failure is returned as an error (transport → not acknowledged). One log entry per outcome (`event`, `reason`, `payment_id` when named).
- [ ] Consumer-declared interface `OutcomeApplier` over `payment.Service.ApplyOutcome`; no SQL in this package.

## Edge cases

| Case | Behaviour |
|---|---|
| Body `not json` / `{}` | `IgnoredMalformed`, log without `payment_id` |
| `payment_id: "not-a-uuid"`, `outcome: "refunded"` | `IgnoredMalformed` |
| `outcome: "processing"` or `"unknown"` | `IgnoredMalformed` (not a provider outcome) |
| Well-formed id, no payment | `IgnoredUnknownPayment` with that `payment_id` (AC-11) |
| Payment already `succeeded`, notification `failed` | `IgnoredAlreadyFinal`, status unchanged (AC-12) |
| Extra field `event_id` | ignored, processed normally |
| Applier returns a DB error | error returned, nothing logged as ignored |

## Definition of Done

- [ ] Unit tests for each AC and edge case pass under `make test`; log assertions check `event`/`reason`/`payment_id`.
- [ ] every Hard Rule inlined above still holds (notification never sets the provider reference; no direct SQL)
- [ ] lint + vet clean
