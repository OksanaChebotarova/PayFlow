---
id: T6
title: "Promote the PaymentService proto, add merchant lookup and the merchant interceptor"
layer: "ports"
deps: ["T2"]
blocks: ["T7", "T8"]
acs: ["AC-05"]
files_hint: ["api/proto/payflow/v1/payment_service.proto", "gen/payflow/v1/", "internal/merchant/", "internal/grpcapi/interceptor.go", "internal/grpcapi/interceptor_test.go", "internal/grpcapi/server.go"]
owner: "Ksym Owly"
estimate: "M"
context_budget: "M"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T6 — Promote the PaymentService proto, add merchant lookup and the merchant interceptor

## Place in the sequence

- **Blocked by:** T2 — Seed fixture and testutil helpers · **Blocks:** T7 — CreatePayment RPC, T8 — GetPayment RPC · **Wave:** 3 (parallel with T4 and T12).
- **Lane:** compile-coupled with T7/T8 through `internal/grpcapi/server.go` and the generated `gen/payflow/v1/` — serialized. The proto change is folded in here (contract-task rule): `paymentServer` already embeds `UnimplementedPaymentServiceServer`, so the regenerated interface compiles green on its own.

## Why (user story)

> **As a** Merchant
> **I want** to read the current status of my payment by its id
> **So that** I learn the final outcome
>
> — `spec.md §4, US-02, verbatim` · full text: [spec.md](../spec.md)

This task establishes the merchant authorization boundary: no RPC handler runs for a missing or unknown merchant.

## Inlined context

> **Chosen:** Option 1 [gRPC metadata + interceptor]. It keeps identity out of the message contract, so step 3 replaces one interceptor (reading an API key from `authorization` metadata instead) without touching the `.proto` messages, the handlers or the payment domain.
>
> — `adr/0002 §Decision outcome, abridged` · full text: [ADR-0002](../adr/0002-carry-merchant-identity-in-grpc-metadata-resolved-by-an-interceptor.md)

> Merchant: identifier in gRPC metadata `x-payflow-merchant-id`, resolved by a unary server interceptor in `internal/grpcapi` against `internal/merchant`; missing or unknown → refused before any handler runs, nothing recorded (ADR-0002). [...] Missing or unknown merchant → `UNAUTHENTICATED`, reason `MERCHANT_UNKNOWN`.
>
> — `sad.md §8, Authentication + Error handling, abridged` · full text: [sad.md](../sad.md)

> ├── merchant/      merchant.go   Merchant, ErrUnknownMerchant
> │                  repository.go lookup of a pre-provisioned merchant by id
> ├── grpcapi/       server.go     PaymentService handlers, merchant interceptor, domain error → gRPC status
>
> — `sad.md §5, internal decomposition, verbatim` · full text: [sad.md](../sad.md)

> Only `internal/grpcapi` translates them, via `errors.Is`, into gRPC status codes plus `google.rpc.ErrorInfo` with a stable `reason`. [...] `gen/` — buf output, committed, **never edited by hand**.
>
> — `CLAUDE.md §Errors, §Layout, abridged` · full text: [CLAUDE.md](../../../../CLAUDE.md)

> `implement` promotes this file to api/proto/payflow/v1/payment_service.proto (replacing the empty placeholder service) and runs `make generate`. Never edit gen/ by hand.
>
> — `contracts/payflow/v1/payment_service.proto, header, verbatim` · full text: [payment_service.proto](../contracts/payflow/v1/payment_service.proto)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([sad.md](../sad.md) · [payment_service.proto](../contracts/payflow/v1/payment_service.proto) · [ADR-0002](../adr/0002-carry-merchant-identity-in-grpc-metadata-resolved-by-an-interceptor.md)) and follow it. Do not guess.

## Data delta

| Column | Type | Constraints | Change |
|---|---|---|---|
| `merchants.id` | uuid | PK `merchants_pkey` | read-only (lookup by identifier on every RPC) |

— `data-model.md §merchants, Access patterns, abridged` · full text: [data-model.md](../data-model.md)

## API contract

- gRPC metadata `x-payflow-merchant-id: <merchant id, a UUID>` required on every `PaymentService` call.
- Error: `UNAUTHENTICATED` + `google.rpc.ErrorInfo{domain: "payflow", reason: "MERCHANT_UNKNOWN"}` — metadata entry missing, not a UUID, or matching no merchant (AC-05); nothing is recorded and nothing is revealed.
- A DB failure during the lookup → `INTERNAL` (SAD §8 "anything else").
- Health service and reflection stay outside the interceptor's refusal (they carry no merchant).

— `contracts/payflow/v1/payment_service.proto, service comment; api-sync-report.md §4, abridged` · full text: [payment_service.proto](../contracts/payflow/v1/payment_service.proto)

## Acceptance criteria

### AC-05 — authorization

> **Given** a request that carries no merchant identifier, or one that matches no pre-provisioned merchant
> **When** it asks to create a payment or to read one
> **Then** the system refuses it, records nothing and reveals nothing about any payment
>
> — `spec.md §5, AC-05, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Copy the staged proto to `api/proto/payflow/v1/payment_service.proto` (drop the STAGED header), `make generate`, commit the `gen/` diff; `buf lint` green.
- [ ] Failing tests first: `internal/merchant/repository_test.go` (integration: `MerchantA` found, random UUID → `ErrUnknownMerchant`); `internal/grpcapi/interceptor_test.go` (bufconn or direct interceptor call with a fake lookup).
- [ ] `internal/merchant/merchant.go` — `Merchant`, `ErrUnknownMerchant`; `repository.go` — `Get(ctx, id uuid.UUID)`.
- [ ] `internal/grpcapi/interceptor.go` — unary interceptor scoped to `payflow.v1.PaymentService` methods: read metadata → parse UUID → lookup → put merchant id in context (unexported key + accessor); otherwise `UNAUTHENTICATED`/`MERCHANT_UNKNOWN`.
- [ ] `internal/grpcapi/server.go` — `NewServer` takes the consumer-declared merchant lookup interface and chains the interceptor.

## Edge cases

| Case | Behaviour |
|---|---|
| No `x-payflow-merchant-id` | `UNAUTHENTICATED` / `MERCHANT_UNKNOWN`; handler never called |
| Value `"abc"` (not a UUID) | same refusal, no DB query |
| Well-formed UUID of no merchant | same refusal |
| Two values for the key | refused (ambiguous identity) |
| Lookup DB error | `INTERNAL`, handler not called |
| `grpc.health.v1.Health/Check` without metadata | served (SERVING) |

## Definition of Done

- [ ] `gen/` matches `make generate` output (CI generate check green).
- [ ] Interceptor unit tests + merchant integration test pass; the refused request reaches no handler (asserted with a spy handler).
- [ ] every Hard Rule inlined above still holds (identity never a message field; error translation only in `internal/grpcapi`)
- [ ] lint + vet clean
