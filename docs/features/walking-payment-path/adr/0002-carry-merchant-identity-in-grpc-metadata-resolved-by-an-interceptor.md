---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead", "Security Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0002 — Carry merchant identity in gRPC metadata, resolved by a server interceptor

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

Every merchant request in this step names its merchant with an identifier that is checked only against the pre-provisioned merchants. Proof of identity (a hashed API key) arrives with roadmap step 3. The spec requires merchant identity to travel "alongside the request, never inside payment data", so that step 3 swaps only the mechanism (spec §6.1, open question OQ-1, due before design). Spec §2 forbids later steps to remove or rename existing input fields. Whatever carries the identifier now must therefore survive step 3 without a contract change.

## Decision drivers

- Spec §2 Goals: the existing input fields never change; spec §7 KPI "reopen count = 0" for steps 3–8.
- Spec §6.1: merchant identity travels with the request, never inside payment data; every merchant-facing read and write is filtered by the recognised merchant.
- Roadmap step 3 already plans "API key in gRPC request metadata, checked by a server interceptor".
- Repo ADR-0004: merchants are served over gRPC; only `internal/grpcapi` maps errors to status codes.

## Considered options

1. **gRPC metadata + unary server interceptor** — the client sends the metadata entry `x-payflow-merchant-id`; an interceptor in `internal/grpcapi` resolves it through `internal/merchant` and puts the merchant id into the request context; handlers read it only from the context.
2. **A `merchant_id` field in every request message** — `CreatePaymentRequest` and `GetPaymentRequest` carry the identifier explicitly.

## Decision outcome

**Chosen:** Option 1. It keeps identity out of the message contract, so step 3 replaces one interceptor (reading an API key from `authorization` metadata instead) without touching the `.proto` messages, the handlers or the payment domain. Option 2 would force step 3 either to remove the field, which reopens this step, or to keep a dead, misleading field.

## Consequences

**Positive**
- Step 3 is local to the interceptor and `internal/merchant`; the payment contract and every handler stay as they are.
- One place enforces "unknown or missing merchant → refuse, record nothing, reveal nothing" (spec AC-05) for every RPC, including future ones.
- Handlers cannot forget scoping: the only merchant id they can get is the one the interceptor recognised.

**Negative**
- The metadata key is an implicit contract, invisible in the `.proto` messages; it must be documented in the service comment and in the `api` stage's contract, or clients will not know to send it.
- Until step 3 the identifier is not a secret: anyone who knows it acts as that merchant (accepted debt, local-only — §2, §11).

**Neutral**
- The interceptor looks the merchant up on every call (one indexed read); caching is unnecessary at this scale.

## Links

- Spec: [[../spec.md]] §6.1, §8 OQ-1, AC-05, AC-06
- SAD: [[../sad.md]] §4
- Related ADR: repo [ADR-0004](../../../adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md)
