---
id: T11
title: "Write the provider HTTP client that classifies a charge attempt as accepted, retryable or refused"
layer: "infra"
deps: []
blocks: ["T13"]
acs: ["AC-13", "AC-14"]
files_hint: ["internal/provider/"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T11 — Write the provider HTTP client that classifies a charge attempt as accepted, retryable or refused

## Place in the sequence

- **Blocked by:** — · **Blocks:** T13 — Worker delivery loop · **Wave:** 1 (only the HTTP contract is needed; parallel with T1, T3, T14).
- **Lane:** own lane (`internal/provider/`).

## Why (user story)

> **As a** Merchant
> **I want** my payment to stay processing while the provider is unreachable and still complete once it is back
> **So that** a provider outage never loses my payment
>
> — `spec.md §4, US-05, verbatim` · full text: [spec.md](../spec.md)

This task turns every possible provider answer into one of three classes the worker can act on safely.

## Inlined context

> | Provider answer | Class | Effect |
> |---|---|---|
> | connection fails, 5xx, or no reply within `PAYFLOW_PROVIDER_TIMEOUT` (default 2 s) | retryable | attempt counted, next attempt 2 s after this one ended, payment stays processing (AC-13) |
> | 2xx whose body cannot be read or carries no provider reference | retryable | same as above. Safe, because a repeat returns the original acceptance (ADR-0006) |
> | 4xx — the provider refuses the request as invalid | refused | job closed as refused, logged, not retried. The payment stays processing until step 7 decides its outcome (spec §3) |
> | 2xx with a provider reference | accepted | reference stored if none yet. A different reference is logged as a conflict and never replaces the first (AC-14) |
>
> — `sad.md §6, attempt classification table, verbatim` · full text: [sad.md](../sad.md)

> **Chosen:** Option 1. Only the HTTP contract proves that a charge request keyed by the payment id is enough for a provider to deduplicate. Swapping the mock for a real provider later then touches only `internal/provider`, the HTTP client.
>
> — `adr/0001 §Decision outcome, verbatim` · full text: [ADR-0001](../adr/0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract.md)

> Interfaces are declared by the consumer and kept small: for example, the worker declares the `Charger` it needs from `internal/provider`.
>
> — `sad.md §5, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read [provider.openapi.yaml](../contracts/provider.openapi.yaml) · [sad.md](../sad.md) in full and follow it. Do not guess.

## Data delta

No DB changes.

## API contract

- Calls `POST {PAYFLOW_PROVIDER_URL}/v1/charges` (`operationId createCharge`), body `ChargeRequest { payment_id: uuid, amount: int64 1..99999999999, currency: UAH|USD|EUR }`, no extra fields.
- `200` `ChargeAcceptance { payment_id, provider_reference (minLength 1) }` → accepted; `400` (no body) → refused; `503` (no body) / any 5xx → retryable.
- No auth header, no Idempotency-Key header — the payment id in the body is the deduplication key (ADR-0006).

— `contracts/provider.openapi.yaml, operationId createCharge + components, abridged` · full text: [provider.openapi.yaml](../contracts/provider.openapi.yaml)

## Acceptance criteria

### AC-13 — cross-context (client side: classify outage answers as retryable)

> **Given** a processing payment whose charge request cannot get through to the provider, because the connection fails, the provider reports an internal failure of its own, or no reply comes back in time
> **When** this lasts for at least three retry intervals and the provider then becomes reachable again
> **Then** the payment stays processing the whole time. The same charge request is delivered again after each fixed delay; a retry is never a new charge request. The payment reaches succeeded once the provider is back, and the merchant never sees a failure caused by the outage
>
> — `spec.md §5, AC-13, verbatim` · full text: [spec.md](../spec.md)

### AC-14 — domain invariant (client side: a repeat answer is an ordinary acceptance)

> **Given** a processing payment whose charge request the provider has already accepted
> **When** the charge request for that payment is delivered to the provider again, for whatever reason
> **Then** the provider takes the money at most once for that payment and answers the repeat with the original acceptance and provider reference. PayFlow treats that answer as an ordinary acceptance. The payment never holds more than one provider reference, and a different reference never replaces the first one recorded (the conflict is logged)
>
> — `spec.md §5, AC-14, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Table-driven failing tests first with `httptest.Server` (no Docker): one row per classification row + timeout + connection refused.
- [ ] `internal/provider/client.go` — `NewClient(baseURL string, timeout time.Duration, *http.Client)`; `Charge(ctx, ChargeRequest) (Attempt, error)` where `Attempt` carries `Class` (`Accepted` / `Retryable` / `Refused`), `ProviderReference`, HTTP status and a short reason for logging.
- [ ] Per-attempt timeout = `PAYFLOW_PROVIDER_TIMEOUT` (passed in; config is wired in T16).
- [ ] No import of `internal/payment` or `internal/mockprovider` — own request/response types.

## Edge cases

| Case | Behaviour |
|---|---|
| Server closes connection without reply | `Retryable` |
| `503` / `500` | `Retryable` |
| Handler sleeps longer than the timeout | `Retryable` after ≈ timeout |
| `200` with `{}` or invalid JSON | `Retryable` |
| `200` with `provider_reference: ""` | `Retryable` |
| `400` / `422` | `Refused` |
| `200` with reference | `Accepted` with that reference |

## Definition of Done

- [ ] Unit tests for every classification row and edge case pass under `make test`.
- [ ] every Hard Rule inlined above still holds (client independent of PayFlow domain and of the mock's code)
- [ ] lint + vet clean
