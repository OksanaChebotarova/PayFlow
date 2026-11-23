---
status: Living
updated_at: "2026-11-17"
---

# Domain Context — PayFlow

## Glossary

- Charge request — PayFlow's request asking the provider to take a payment's amount; it carries the payment id as its deduplication key, so a repeated delivery never takes money twice. A retry delivers the same charge request again rather than creating a new one; a payment has exactly one charge request unless a later roadmap step says otherwise. NOT the payment.
- Final status — succeeded, declined or failed; once reached it never changes. NOT unknown (outcome not yet learned).
- Merchant — a business client of PayFlow that asks to collect payments for its orders and reads their outcome. NOT the payer (the person whose money moves; PayFlow never sees them).
- Order id — the merchant's own identifier of the order a payment pays for. NOT the payment id (PayFlow's identifier).
- Payment — PayFlow's record of one merchant request to collect an amount in a currency for one order, carrying its payment status. NOT money (money never passes through PayFlow) and NOT a charge request.
- Payment status — processing, succeeded, declined, failed or unknown. All five are part of the contract from roadmap step 2, although only step 7 produces unknown. NOT the provider's own status vocabulary.
- Provider — the external payment service that actually moves money; played by the mock provider in tests and the demo. NOT PayFlow.
- Provider notification — the provider's asynchronous message reporting a charge outcome for a payment id; a source of a final status. The first final result recorded wins, even when results arrive at the same time; from roadmap step 7, status checks are a second source under the same rule. NOT the provider's immediate reply to a charge request (acceptance only).
- Provider reference — the provider's own identifier for a charge, kept for later lookups. NOT the payment id.

## Invariants

- A payment in a final status can never change status.
- Money never passes through PayFlow; it only tracks status.

## Out of scope

- Payer / customer — PayFlow never interacts with them.
