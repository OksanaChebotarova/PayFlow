---
id: T14
title: "Give the mock provider its charge endpoint (dedupe by payment id), behaviour modes and /control routes"
layer: "tests"
deps: []
blocks: ["T15"]
acs: ["AC-13", "AC-14"]
files_hint: ["internal/mockprovider/router.go", "internal/mockprovider/charges.go", "internal/mockprovider/control.go", "internal/mockprovider/state.go", "internal/mockprovider/mockprovider_test.go"]
owner: "Ksym Owly"
estimate: "M"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T14 — Give the mock provider its charge endpoint (dedupe by payment id), behaviour modes and /control routes

## Place in the sequence

- **Blocked by:** — · **Blocks:** T15 — Mock notifier and mockprovider wiring · **Wave:** 1 (only the provider contract is needed).
- **Lane:** `internal/mockprovider/` shared with T15 — serialized by the dependency.

## Why (user story)

> **As a** Merchant
> **I want** a repeated charge request for the same payment never to take money twice
> **So that** a lost provider reply never double-charges my customer
>
> — `spec.md §4, US-06, verbatim` · full text: [spec.md](../spec.md)

This task builds the Provider stand-in whose deduplication and failure modes the outage and charge-once checks run against.

## Inlined context

> The mock provider's behaviour is part of this step's contract. [...] A repeated charge request for the same payment id gets back the original acceptance and provider reference.
>
> — `spec.md §1, abridged` · full text: [spec.md](../spec.md)

> **Hard rule (ADR-0001):** the mock talks to PayFlow only through the provider HTTP contract, keeps its own state in memory and never imports PayFlow's domain packages or touches its database.
>
> — `sad.md §3, Trust boundary, abridged` · full text: [sad.md](../sad.md)

> **Chosen:** Option 1 [test-only HTTP control endpoints]. End-to-end tests then drive the real mock binary [...]. The mock keeps its in-memory charge state for the whole scenario. AC-13's three failure kinds map one-to-one onto modes.
>
> — `adr/0007 §Decision outcome, abridged` · full text: [ADR-0007](../adr/0007-control-the-mock-provider-through-test-only-http-control-endpoints.md)

**Fallback:** insufficient or contradicted by the code → read [provider.openapi.yaml](../contracts/provider.openapi.yaml) in full and follow it. Do not guess.

## Data delta

No DB changes. (State lives in the mock's memory, lost on restart.)

## API contract

- `POST /v1/charges` — `ChargeRequest { payment_id uuid, amount int64 1..99999999999, currency UAH|USD|EUR }`, `additionalProperties: false`. Body not matching → `400`, no body. Per mode:

  | Mode | Answer | Charge taken? |
  |---|---|---|
  | `notify` (default) | `200` acceptance | first time only |
  | `silent` | `200` acceptance | first time only |
  | `unavailable` | `503`, no body | no |
  | `drop` | connection closed without a reply | no |
  | `hang` | no reply until the client gives up | first time only (acceptance remembered, never returned) |

  `200` body `ChargeAcceptance { payment_id, provider_reference }` — same reference on every answer for one payment id. Every request, in every mode, is recorded as a delivery attempt.
- `PUT /control/mode` — `MockModeChange { mode }` → `204`; unknown mode / unreadable body → `400`, mode unchanged. Mode is global and applies to the next charge request.
- `GET /control/payments/{payment_id}` → `200` `MockPaymentRecord { payment_id, charge_count, provider_reference|null, attempts: [{arrived_at, mode}] oldest first, notification_sent_at|null }`; never-seen id → `charge_count 0`, `attempts []`; non-UUID path → `400`.
- `GET /healthz` unchanged.

— `contracts/provider.openapi.yaml, createCharge / setMockMode / getMockPaymentRecord, abridged` · full text: [provider.openapi.yaml](../contracts/provider.openapi.yaml)

## Acceptance criteria

### AC-13 — cross-context (mock side: the three outage shapes)

> **Given** a processing payment whose charge request cannot get through to the provider, because the connection fails, the provider reports an internal failure of its own, or no reply comes back in time
> **When** this lasts for at least three retry intervals and the provider then becomes reachable again
> **Then** the payment stays processing the whole time. The same charge request is delivered again after each fixed delay; a retry is never a new charge request. The payment reaches succeeded once the provider is back, and the merchant never sees a failure caused by the outage
>
> — `spec.md §5, AC-13, verbatim` · full text: [spec.md](../spec.md)

### AC-14 — domain invariant (mock side: charge at most once)

> **Given** a processing payment whose charge request the provider has already accepted
> **When** the charge request for that payment is delivered to the provider again, for whatever reason
> **Then** the provider takes the money at most once for that payment and answers the repeat with the original acceptance and provider reference. PayFlow treats that answer as an ordinary acceptance. The payment never holds more than one provider reference, and a different reference never replaces the first one recorded (the conflict is logged)
>
> — `spec.md §5, AC-14, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing unit tests first (`httptest`, no Docker) — one per mode row, dedupe, control routes.
- [ ] `state.go` — mutex-guarded map `payment_id → record` (charge count, reference, first acceptance, attempts, notification time) + current mode; injectable clock.
- [ ] `charges.go` — strict JSON decode (`DisallowUnknownFields`), validation → 400; record attempt; act per mode (`drop` via `http.Hijacker` close; `hang` blocks until the request context ends).
- [ ] `control.go` — `PUT /control/mode`, `GET /control/payments/{payment_id}`.
- [ ] `router.go` — `NewRouter(state, …)` mounts provider + control + `/healthz`. No import of any PayFlow domain package.

## Edge cases

| Case | Behaviour |
|---|---|
| Same payment id ×3 in `notify` | `charge_count 1`, same reference ×3, 3 attempts |
| `hang` then `notify` for one id | `charge_count 1`; the `notify` answer returns the remembered acceptance |
| `unavailable` / `drop` | `charge_count 0`, attempts recorded with their mode |
| Body with an extra field or `currency: "uah"` | `400`, no charge |
| `PUT /control/mode {"mode":"explode"}` | `400`, mode unchanged |
| Concurrent repeats for one id | still `charge_count 1` (race-free under `-race`) |

## Definition of Done

- [ ] Unit tests for every mode, dedupe and control route pass under `make test` (incl. `go test -race ./internal/mockprovider/...`).
- [ ] every Hard Rule inlined above still holds (no PayFlow domain imports, no DB)
- [ ] lint + vet clean
