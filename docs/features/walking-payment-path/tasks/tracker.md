# Tracker — walking-payment-path

> Status of every task in the epic. `implement` updates `done` as it commits each task.
> States: `todo` · `in_progress` · `blocked` · `review` · `done`.

| # | Task | Layer | Owner | Estimate | Blocked by | Status |
|---|---|---|---|---|---|---|
| T1 | Promote the staged merchants, payments and jobs migrations into live goose files | migration | Ksym Owly | S | — | done |
| T2 | Add the merchant seed fixture and the testutil fixture helpers | infra | Ksym Owly | S | T1 | done |
| T3 | Define the payment domain types, five statuses, sentinels and all-violations validation | domain | Ksym Owly | S | — | done |
| T4 | Implement payment Create (payment + charge job in one transaction) and merchant-scoped Get | app | Ksym Owly | M | T2, T3 | done |
| T5 | Add the conditional final-outcome update and the set-if-empty provider-reference update | infra | Ksym Owly | M | T4 | done |
| T6 | Promote the PaymentService proto, add merchant lookup and the merchant interceptor | ports | Ksym Owly | M | T2 | done |
| T7 | Implement the CreatePayment RPC with INVALID_PAYMENT field violations and TRY_AGAIN | ports | Ksym Owly | M | T4, T6 | done |
| T8 | Implement the GetPayment RPC with a byte-identical PAYMENT_NOT_FOUND answer | ports | Ksym Owly | S | T4, T6 | done |
| T9 | Build the webhook package: parse a provider notification, apply or ignore it with a logged reason | app | Ksym Owly | S | T5 | done |
| T10 | Serve POST /v1/provider-notifications: 204 when recorded or ignored, 503 when not recorded | ports | Ksym Owly | S | T9 | done |
| T11 | Write the provider HTTP client that classifies a charge attempt as accepted, retryable or refused | infra | Ksym Owly | S | — | done |
| T12 | Write the worker's jobs SQL: claim with SKIP LOCKED, reschedule after the fixed delay, close | infra | Ksym Owly | S | T2 | done |
| T13 | Build the worker loop: skip final payments, deliver, record acceptance, retry after the fixed delay | app | Ksym Owly | M | T5, T11, T12 | done |
| T14 | Give the mock provider its charge endpoint (dedupe by payment id), behaviour modes and /control routes | tests | Ksym Owly | M | — | done |
| T15 | Add the mock's success notifier and wire cmd/mockprovider with its notify URL and starting mode | wiring | Ksym Owly | S | T14 | done |
| T16 | Wire cmd/api and cmd/worker with the new services and the worker's PAYFLOW_* settings | wiring | Ksym Owly | S | T7, T8, T10, T13 | done |
| T17 | Make the compose stack local-only, add the seed job and the provider/notify URLs | wiring | Ksym Owly | S | T2, T15, T16 | done |
| T18 | Add the e2e harness, make test-e2e + CI job, and the walking-path scenario with its timing checks | tests | Ksym Owly | M | T17 | done |
| T19 | Add e2e scenarios for the three provider-outage shapes and for charge-once after a lost acceptance | tests | Ksym Owly | S | T18 | done |
| T20 | Add e2e scenarios for notification rules (unknown, final, declined/failed, malformed) and the p95 latency check | tests | Ksym Owly | S | T18 | done |
| T21 | Review R3: reschedule a job whose attempt failed after the provider call | app | Ksym Owly | S | T13 | done |
| T22 | Review R4: reject NUL in order_id; database rejection of input is non-retryable | domain | Ksym Owly | S | T7 | done |
| T23 | Review R11: release hang-mode requests on mock shutdown | tests | Ksym Owly | S | T15 | done |
| T24 | Review R1, R5, R8, R9, R10: e2e gap bound, own compose project, latency gating, CI cache, readiness ctx | tests | Ksym Owly | S | T19, T20 | done |
| T25 | Review R2, R6, R7: docs sync (retry formula, mock modes, test-e2e command) | docs | Ksym Owly | S | T24 | done |
| T26 | Review N6, N7: guarded post-failure reschedule; failure-branch tests | app | Ksym Owly | S | T21 | done |
| T27 | Review N8: no reply to a hang-mode request released on shutdown | tests | Ksym Owly | S | T23 | done |
| T28 | Review N1, N2, N3: clear a leftover e2e stack before the port probe; bound every docker call | tests | Ksym Owly | S | T24 | done |
| T29 | Review N4, N5: nightly run out of the push concurrency group; latency-job diagnostics | tests | Ksym Owly | S | T24 | done |
| T30 | Review N9, N10, N11: NUL rule in the contract; post-failure retry in SAD and ADR-0004; task-card formula | docs | Ksym Owly | S | T22, T26 | done |

**Total:** 30 tasks (T21–T25 from review 2026-11-25, T26–T30 from review 2026-11-26), ~18.5 person-days (S ≈ 0.5 d, M ≈ 1 d).
