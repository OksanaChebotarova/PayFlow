---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0006 — Use the payment id as the provider's deduplication and correlation key

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

A charge request can reach the provider more than once: after a lost reply, a retry during an outage, or a worker crash. The provider must take the money at most once (spec AC-14). Provider notifications must also find their payment, even when one arrives before PayFlow has recorded the provider's acceptance and so does not know the provider reference yet. The spec's adversarial review named this the sharpest failure vector (spec §1, AC-10). No real provider is planned: the mock provider is the only Provider, so the HTTP contract between `internal/provider` and the mock belongs entirely to this project. Its job is to prove the charge-once rule and to be easy to explain.

## Decision drivers

- Top-3 quality goal 2, charge-once: at most 1 charge per payment at the provider (spec §6 NFR), counted by the mock per payment id.
- Spec AC-10: a notification arriving before the acceptance is recorded still applies; the notification never sets the provider reference.
- Simplicity: the contract serves only the mock; nothing should exist that only a real provider would need.

## Considered options

1. **Payment id in the body, used for both deduplication and correlation** — the charge request body is `{payment_id, amount, currency}`; the mock deduplicates by `payment_id` and answers a repeat with the original acceptance and provider reference; a notification is `{payment_id, outcome}`.
2. **Payment id in the body plus an `Idempotency-Key` header** — the same, with the deduplication key also sent in the industry-style header; the mock must reject a mismatch between header and body.
3. **Correlate notifications by provider reference** — the provider's own id identifies the charge in notifications, as many real providers do; PayFlow looks the payment up by its recorded reference.

## Decision outcome

**Chosen:** Option 1. With the payment id as the single key, a notification can be applied before PayFlow learns the provider reference, which closes AC-10. A repeat delivery is recognisable by the same value it always carries. Option 3 reopens the early-notification race: a notification would name a reference PayFlow has not stored yet. Option 2 adds a header/body mismatch case to build and test with no benefit while the mock is the only provider.

## Consequences

**Positive**
- One key across the boundary: the worker never needs the provider reference to deliver, and the notification intake never needs it to apply an outcome.
- The mock's per-payment-id charge counter is the direct measurement for the NFR "charges per payment at provider: at most 1".
- A repeat answer is an ordinary acceptance to PayFlow (AC-14), so the worker has no special "duplicate" path.

**Negative**
- If a real provider is ever added, its adapter in `internal/provider` will probably have to send an idempotency header and may have to map the provider's own correlation scheme. The domain stays unchanged, but the adapter is not free.
- The provider reference is kept only for later lookups (status checks in step 7), not for correlation.

**Neutral**
- The payment id is a UUIDv7 and reveals creation time to the provider; harmless here, since the provider is the mock.

## Links

- Spec: [[../spec.md]] §1 (adversarial review, mock behaviour), AC-10, AC-11, AC-14, AC-17
- SAD: [[../sad.md]] §4, §6
- Related ADR: [[0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract]], [[0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing]]
