---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-18"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0009 — Accept the currency as a plain string validated against the supported set

- **Status:** Accepted
- **Date:** 2026-11-18
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

A Merchant creates a payment in a currency from a supported set: exactly UAH, USD or EUR, in upper case. A value outside the set, including the lower-case "uah", must be refused, and the answer must name the supported currencies (spec AC-03). The input fields defined in this step can never be removed or renamed, and their meaning never changes (spec §2). The field's wire type is therefore effectively permanent. It is seen by the gRPC contract, the payment domain's validation and the database constraint.

## Decision drivers

- Spec AC-03: "uah" must reach validation and be refused with a message naming the supported set.
- Spec §2: existing input fields never change; spec §7 reopen-count KPI.
- Repo ADR-0003: invariants are DB constraints too (CHECK on the stored currency).

## Considered options

1. **Plain string** — `string currency` in the create request carries the code ("UAH", "USD", "EUR"); `internal/payment` validates it case-sensitively against the supported set, and a CHECK constraint mirrors the set. The payment status in responses stays a proto enum (all five values from the start, plus the required `UNSPECIFIED = 0`), because the server produces it.
2. **Proto enum** — `Currency currency` with `CURRENCY_UNSPECIFIED`, `UAH`, `USD`, `EUR`.

## Decision outcome

**Chosen:** Option 1. Only a string can carry "uah" to the validation that AC-03 describes. With an enum, AC-03's case would degrade to "unspecified or unknown number". Adding a currency later changes code and a CHECK constraint but not the wire contract.

## Consequences

**Positive**
- AC-03 is testable exactly as written; the invalid-field answer names the field and the supported set (BadRequest field violation, §8).
- Easy to call by hand (`grpcurl`) and to read in logs.
- A new currency is a code + migration change, never a contract change.

**Negative**
- The supported set is not visible in the generated types; it is documented in the `.proto` comment and in the `api` stage's contract.
- Validation is the server's job; generated clients cannot reject a bad currency before sending.

**Neutral**
- Amount is an `int64` count of minor units (1 … 99 999 999 999), stored as `BIGINT` with a CHECK; it is independent of this decision.

## Links

- Spec: [[../spec.md]] AC-02, AC-03, AC-04b, §2
- SAD: [[../sad.md]] §8
- Related ADR: repo [ADR-0003](../../../adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md), repo [ADR-0004](../../../adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md)
