---
id: T10
title: "Serve POST /v1/provider-notifications: 204 when recorded or ignored, 503 when not recorded"
layer: "ports"
deps: ["T9"]
blocks: ["T16"]
acs: ["AC-09", "AC-09b"]
files_hint: ["internal/httpapi/router.go", "internal/httpapi/notifications.go", "internal/httpapi/notifications_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "S"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T10 — Serve POST /v1/provider-notifications: 204 when recorded or ignored, 503 when not recorded

## Place in the sequence

- **Blocked by:** T9 — Webhook notification handling · **Blocks:** T16 — api and worker wiring · **Wave:** 6.
- **Lane:** own lane (`internal/httpapi/`).

## Why (user story)

> **As a** Provider
> **I want** to notify PayFlow of a charge's outcome for a payment id and have every notification acknowledged once PayFlow has recorded its effect
> **So that** I stop delivering what PayFlow has and redeliver what it could not record, and the payment reflects the outcome
>
> — `spec.md §4, US-03, verbatim` · full text: [spec.md](../spec.md)

This task puts the webhook decision on the wire: acknowledged means recorded or deliberately ignored, never "maybe".

## Inlined context

> The HTTP notification intake answers 2xx once the effect is recorded or the notification is deliberately ignored, and 5xx when the effect could not be recorded (AC-09b).
>
> — `sad.md §8, Error handling, abridged` · full text: [sad.md](../sad.md)

> **Hard rule:** R1 — Unsigned provider-notification intake [...] Closed by roadmap step 6. Refusing malformed notifications, authenticity checks and event deduplication belong to roadmap step 6.
>
> — `sad.md §11, R1` + `openapi.yaml receiveProviderNotification, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read [openapi.yaml](../contracts/openapi.yaml) · [sad.md](../sad.md) in full and follow it. Do not guess.

## Data delta

No DB changes.

## API contract

- `POST /v1/provider-notifications` (`operationId receiveProviderNotification`), `security: []`, body `application/json` `ProviderNotification`.
- `204` — applied, or ignored as malformed / unknown payment / already final. No body.
- `503` — PayFlow could not record the effect; payment unchanged; redelivery handled as new (AC-09b).
- `500` — unexpected server error (treated by the Provider like 503).
- `GET /healthz` unchanged.

— `contracts/openapi.yaml, operationId receiveProviderNotification, abridged` · full text: [openapi.yaml](../contracts/openapi.yaml)

## Acceptance criteria

### AC-09 — cross-context

> **Given** a processing payment whose charge request the provider accepted
> **When** the provider notifies a successful charge for that payment id
> **Then** the payment becomes succeeded, the provider's notification is acknowledged only after that status is recorded, and the merchant's next read shows succeeded — within 5 seconds of the merchant's create being acknowledged, on every run
>
> — `spec.md §5, AC-09, verbatim` · full text: [spec.md](../spec.md)

### AC-09b — error

> **Given** a provider notification for a payment
> **When** PayFlow is running but cannot record the notification's effect
> **Then** the notification is not acknowledged and the payment is unchanged; when the provider delivers it again, it is handled as if it were the first delivery (AC-09, AC-16), or as already final (AC-12)
>
> — `spec.md §5, AC-09b, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing tests first: unit (`httptest`, fake handler) for 204 on each `Result`, 503 on a DB-class error, 500 on anything else; integration (`//go:build integration`) on a real DB — success notification → 204 and status `succeeded`; then the same request against a closed pool → 503 and the row unchanged; redelivery with a live pool → 204.
- [ ] `internal/httpapi/notifications.go` — handler reading the body (size-limited), calling the consumer-declared `NotificationHandler`.
- [ ] `internal/httpapi/router.go` — `NewRouter` takes the handler and mounts the route; `/healthz` untouched.

## Edge cases

| Case | Behaviour |
|---|---|
| Malformed body | `204` (acknowledged, logged by T9) — never 4xx in this step |
| DB unreachable during apply | `503`, payment unchanged |
| Redelivery after a 503 | Handled as first delivery → `204` |
| Oversized body | read capped; treated as malformed → `204` |

## Definition of Done

- [ ] Handler returns the spec'd outcome for AC-09 and AC-09b (unit + integration tests green).
- [ ] every Hard Rule inlined above still holds (no auth added; plain status codes, no error body)
- [ ] lint + vet clean
