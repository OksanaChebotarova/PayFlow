---
id: T15
title: "Add the mock's success notifier and wire cmd/mockprovider with its notify URL and starting mode"
layer: "wiring"
deps: ["T14"]
blocks: ["T17"]
acs: ["AC-09"]
files_hint: ["internal/mockprovider/notifier.go", "internal/mockprovider/notifier_test.go", "cmd/mockprovider/main.go", "internal/config/config.go", "internal/config/config_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "S"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T15 — Add the mock's success notifier and wire cmd/mockprovider with its notify URL and starting mode

## Place in the sequence

- **Blocked by:** T14 — Mock charges, modes and control routes · **Blocks:** T17 — Compose stack · **Wave:** 2.
- **Lane:** shares `internal/config/config.go` with T16 — serialized; `internal/mockprovider/` with T14.

## Why (user story)

> **As a** Provider
> **I want** to notify PayFlow of a charge's outcome for a payment id and have every notification acknowledged once PayFlow has recorded its effect
> **So that** I stop delivering what PayFlow has and redeliver what it could not record, and the payment reflects the outcome
>
> — `spec.md §4, US-03, verbatim` · full text: [spec.md](../spec.md)

This task closes the loop the walking path needs: in `notify` mode the mock tells PayFlow the charge succeeded.

## Inlined context

> The mock provider makes exactly one delivery attempt per notification and ignores the answer; it never redelivers on its own. Redelivery (AC-09b) is a test action.
>
> — `sad.md §6, after Critical flow 3, abridged` · full text: [sad.md](../sad.md)

> | mockprovider | `PAYFLOW_MOCKPROVIDER_NOTIFY_URL` | required (compose: the api's notification route on `http://api:8080`) | where provider notifications are sent |
> | mockprovider | `PAYFLOW_MOCKPROVIDER_MODE` | `notify` | starting behaviour mode (ADR-0007) |
>
> — `sad.md §7, New configuration, verbatim` · full text: [sad.md](../sad.md)

> NFR: Mock provider success notification (default mode) — sent ≤ 1 s after acceptance — mock timestamps in the end-to-end test.
>
> — `spec.md §6, NFR row, abridged` · full text: [spec.md](../spec.md)

**Fallback:** insufficient or contradicted by the code → read [provider.openapi.yaml](../contracts/provider.openapi.yaml) · [sad.md](../sad.md) in full and follow it. Do not guess.

## Data delta

No DB changes.

## API contract

- Webhook `providerNotification` (`operationId sendProviderNotification`): `POST {PAYFLOW_MOCKPROVIDER_NOTIFY_URL}` with `{payment_id, outcome: "succeeded"}`, **once per payment id**, within 1 s of an acceptance in `notify` mode — "unless one was already sent for this payment id". One attempt, answer ignored. Records `notification_sent_at` for `GET /control/payments/{id}`.

— `contracts/provider.openapi.yaml, webhooks.providerNotification + createCharge mode table, abridged` · full text: [provider.openapi.yaml](../contracts/provider.openapi.yaml)

## Acceptance criteria

### AC-09 — cross-context (mock side: the success notification)

> **Given** a processing payment whose charge request the provider accepted
> **When** the provider notifies a successful charge for that payment id
> **Then** the payment becomes succeeded, the provider's notification is acknowledged only after that status is recorded, and the merchant's next read shows succeeded — within 5 seconds of the merchant's create being acknowledged, on every run
>
> — `spec.md §5, AC-09, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing tests first: `notifier_test.go` (an `httptest` receiver gets exactly one POST within 1 s after a `notify` acceptance; none in `silent`; a repeat acceptance sends nothing new); `config_test.go` (required notify URL, mode validated against the five modes).
- [ ] `internal/mockprovider/notifier.go` — async send after acceptance (goroutine, short client timeout), records `notification_sent_at`.
- [ ] `internal/config/config.go` — `MockProvider.NotifyURL` (required), `MockProvider.Mode` (default `notify`).
- [ ] `cmd/mockprovider/main.go` — build state with the starting mode, notifier, router.

## Edge cases

| Case | Behaviour |
|---|---|
| Receiver answers 503 or is down | Logged; never retried |
| `hang` accepted, later `notify` repeat | Notification sent once, after the `notify` answer |
| Missing `PAYFLOW_MOCKPROVIDER_NOTIFY_URL` | Start-up fails fast |

## Definition of Done

- [ ] Notifier and config unit tests pass under `make test`; `go build ./cmd/mockprovider` green.
- [ ] every Hard Rule inlined above still holds (one attempt, no redelivery)
- [ ] lint + vet clean
