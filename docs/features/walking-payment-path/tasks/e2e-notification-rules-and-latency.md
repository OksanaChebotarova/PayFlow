---
id: T20
title: "Add e2e scenarios for notification rules (unknown, final, declined/failed, malformed) and the p95 latency check"
layer: "tests"
deps: ["T18"]
blocks: []
acs: ["AC-11", "AC-12", "AC-16", "AC-17"]
files_hint: ["test/e2e/notifications_test.go", "test/e2e/latency_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T20 — Add e2e scenarios for notification rules (unknown, final, declined/failed, malformed) and the p95 latency check

## Place in the sequence

- **Blocked by:** T18 — E2E harness and walking path · **Blocks:** — · **Wave:** 10 (parallel with T19).
- **Lane:** own files; scenarios that switch the mock mode run sequentially.

## Why (user story)

> **As a** Merchant
> **I want** a notification about an unknown payment, or about a payment that already has a final status, to change nothing and leave a recorded reason
> **So that** the answer I already got stays the answer
>
> — `spec.md §4, US-04, verbatim` · full text: [spec.md](../spec.md)

This task proves the "an irrelevant notification never changes a payment" rule through the real intake, plus the merchant-API latency NFR.

## Inlined context

> Redelivery (AC-09b) and notifications with other outcomes (AC-12, AC-16, AC-17) are sent by the tests directly to PayFlow's intake.
>
> — `contracts/provider.openapi.yaml, webhooks.providerNotification, abridged` · full text: [provider.openapi.yaml](../contracts/provider.openapi.yaml)

> Tests can switch it to accept and stay silent, and then deliver the notification themselves (AC-10, AC-12, AC-16, AC-17).
>
> — `spec.md §1, abridged` · full text: [spec.md](../spec.md)

> **QG-4** When: on the local compose stack, one merchant issues 100 sequential creates, then 100 reads by id. Then: "Create acknowledged, p95 ≤ 200 ms"; "Read by id, p95 ≤ 100 ms". How verify: the test records each call's client-side latency, computes p95 and fails when a threshold is exceeded.
>
> — `sad.md §10, QG-4, abridged` · full text: [sad.md](../sad.md)

> R6 — The p95 latency test (QG-4) is noisy on a shared CI runner. Mitigation: 100 sequential calls after a warm-up; if it flakes, run it as its own CI job and track the trend.
>
> — `sad.md §11, R6, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read [openapi.yaml](../contracts/openapi.yaml) · [sad.md](../sad.md) in full and follow them. Do not guess.

## Data delta

No DB changes.

## API contract

Internal — no API surface. Sends `POST http://127.0.0.1:8080/v1/provider-notifications` `{payment_id, outcome}` and expects `204` for every case here; reads via `GetPayment`; log assertions via `docker compose logs api`.

## Acceptance criteria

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

- [ ] `test/e2e/notifications_test.go` (`//go:build e2e`): mode `silent` → create → wait for acceptance → POST `declined` (and a second payment `failed`) → `204`, read shows it (AC-16); POST `succeeded` to that final payment → `204`, status unchanged, log "already final" (AC-12); random UUIDv7 → `204`, log "unknown payment" with the id (AC-11); malformed bodies → `204`, log "malformed" (AC-17).
- [ ] `test/e2e/latency_test.go` (`//go:build e2e`): warm-up, 100 sequential creates then 100 reads, p95 ≤ 200 ms / ≤ 100 ms.
- [ ] Restore mode `notify` at the end of each scenario.

## Edge cases

| Case | Behaviour |
|---|---|
| Body `{}` / `not json` / outcome `refunded` | `204`, nothing changes, malformed log |
| Final payment, same outcome again | `204`, unchanged, already-final log |
| Latency over threshold on a noisy runner | Test fails with the measured p95 (R6: move to its own job if it flakes) |

## Definition of Done

- [ ] `make test-e2e` runs these scenarios green; each ignored case's log line is asserted with its `payment_id` when named.
- [ ] every Hard Rule inlined above still holds
- [ ] lint + vet clean
