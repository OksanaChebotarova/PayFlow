---
id: T19
title: "Add e2e scenarios for the three provider-outage shapes and for charge-once after a lost acceptance"
layer: "tests"
deps: ["T18"]
blocks: []
acs: ["AC-13", "AC-14"]
files_hint: ["test/e2e/outage_test.go"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "S"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T19 — Add e2e scenarios for the three provider-outage shapes and for charge-once after a lost acceptance

## Place in the sequence

- **Blocked by:** T18 — E2E harness and walking path · **Blocks:** — · **Wave:** 10 (parallel with T20).
- **Lane:** own file; the mock's mode is global, so scenarios run sequentially (no `t.Parallel`).

## Why (user story)

> **As a** Merchant
> **I want** my payment to stay processing while the provider is unreachable and still complete once it is back
> **So that** a provider outage never loses my payment
>
> — `spec.md §4, US-05, verbatim` · full text: [spec.md](../spec.md)

This task proves the two rules "an outage never loses a payment" and "a repeated charge request never charges twice" on the real stack.

## Inlined context

> **QG-2 How verify:** the spec's "outage test (AC-13), provider down ≥ 3 intervals", run once per mode on the compose stack: the mock's attempt list shows ≥ 3 failed attempts, each separated from the previous attempt's end by ≥ 2 s (the upper tolerance is set by the `plan-tests` stage), then one accepted attempt, and a final read shows succeeded. For AC-14 the test makes the worker deliver again after an acceptance and reads the mock's charge count: 1, with the same provider reference returned both times and stored once. [...] mock modes `drop` → connection fails, `unavailable` → provider internal failure, `hang` → no reply within the 2 s provider timeout [...] in `hang` mode [...] consecutive arrivals at the mock are further apart than 2 s.
>
> — `sad.md §10, QG-2, abridged` · full text: [sad.md](../sad.md)

> `hang` therefore models both "no reply in time" (AC-13) and "the acceptance never arrives" (AC-14): the next delivery in `notify` or `silent` mode gets the remembered acceptance, and the charge count stays 1.
>
> — `contracts/provider.openapi.yaml, createCharge, verbatim` · full text: [provider.openapi.yaml](../contracts/provider.openapi.yaml)

**Fallback:** insufficient or contradicted by the code → read [sad.md](../sad.md) §6/§10 in full and follow it. Do not guess.

## Data delta

No DB changes.

## API contract

Internal — no API surface. Uses `PUT /control/mode`, `GET /control/payments/{id}` (`attempts[].arrived_at`, `attempts[].mode`, `charge_count`, `provider_reference`) and `GetPayment`.

## Acceptance criteria

### AC-13 — cross-context

> **Given** a processing payment whose charge request cannot get through to the provider, because the connection fails, the provider reports an internal failure of its own, or no reply comes back in time
> **When** this lasts for at least three retry intervals and the provider then becomes reachable again
> **Then** the payment stays processing the whole time. The same charge request is delivered again after each fixed delay; a retry is never a new charge request. The payment reaches succeeded once the provider is back, and the merchant never sees a failure caused by the outage
>
> — `spec.md §5, AC-13, verbatim` · full text: [spec.md](../spec.md)

### AC-14 — domain invariant

> **Given** a processing payment whose charge request the provider has already accepted
> **When** the charge request for that payment is delivered to the provider again, for whatever reason
> **Then** the provider takes the money at most once for that payment and answers the repeat with the original acceptance and provider reference. PayFlow treats that answer as an ordinary acceptance. The payment never holds more than one provider reference, and a different reference never replaces the first one recorded (the conflict is logged)
>
> — `spec.md §5, AC-14, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] `test/e2e/outage_test.go` (`//go:build e2e`), table over `drop`, `unavailable`, `hang`: set mode → create → poll reads (all `PROCESSING`, never an error) until ≥ 3 failed attempts → set `notify` → `SUCCEEDED`; assert gaps ≥ 2 s, every attempt for the same payment id, `charge_count == 1`.
- [ ] Charge-once: `hang` → create → wait for one attempt → `notify` → `SUCCEEDED`; assert `charge_count == 1`, stored reference (via a later read path or DB) equals the mock's `provider_reference`.

## Edge cases

| Case | Behaviour |
|---|---|
| A read during the outage | `PROCESSING`, never an error |
| `hang` gap | > 2 s between arrivals (timeout + delay) |
| Upper gap tolerance | Taken from `plan-tests`; until then assert only the lower bound |

## Definition of Done

- [ ] `make test-e2e` runs the three outage modes and the charge-once scenario green.
- [ ] every Hard Rule inlined above still holds (outages via modes, never mock restarts)
- [ ] lint + vet clean
