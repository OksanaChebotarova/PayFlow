## Summary

Ships roadmap step 2, the **walking payment path**. A merchant creates a payment over gRPC, a worker
delivers the charge request to the mock provider, and the provider's notification moves the payment
to a final status. Three rules hold along the way, each with its own end-to-end check: an outage
keeps the payment `processing` until it is charged, a notification that changes nothing is ignored,
and a repeated charge request never charges twice
([spec](docs/features/walking-payment-path/spec.md), [changelog](docs/features/walking-payment-path/_ship/changelog.md)).

> This branch (`docs/foundation`) is the first PR against `main`, so it also carries the foundation
> history: idea brief, roadmap, architecture map, foundation ADRs and the step 1 repo skeleton
> (`scaffold: materialize skeleton`). Those were committed before this feature; they are not part of
> the walking-path review.

## Acceptance criteria

- AC-01 — a valid create records a `processing` payment and exactly one pending charge request ✓
- AC-02 / AC-03 / AC-04 — out-of-range amount, unsupported currency, empty / too long / NUL order id are refused, nothing created ✓
- AC-04b — every invalid field is reported in one answer ✓
- AC-05 — an unknown or missing merchant is refused and learns nothing ✓
- AC-06 — another merchant's payment reads exactly like a missing one ✓
- AC-07 — a merchant reads its own payment: status, amount, currency, order id ✓
- AC-08 — a malformed or unknown id → "no such payment" ✓
- AC-09 — a success notification makes the payment `succeeded` within 5 s, acknowledged only after it is recorded ✓
- AC-09b — a notification PayFlow cannot record is not acknowledged; redelivery is handled as new ✓
- AC-10 — a notification that arrives before the acceptance is recorded still wins; the acceptance only stores the reference ✓
- AC-11 — a notification for an unknown payment is acknowledged, changes nothing, and is logged ✓
- AC-12 / AC-12b — a final status is never overwritten; with concurrent outcomes the first one recorded wins ✓
- AC-13 — a provider outage of ≥ 3 retry intervals keeps the payment `processing`; the same request is redelivered every 2 s and then succeeds ✓
- AC-14 — the provider charges at most once per payment; a second, different reference never replaces the first ✓
- AC-15 — a payment never exists without its charge request (TRY_AGAIN) ✓
- AC-16 — declined / failed notifications set that final status ✓
- AC-17 — a malformed notification is acknowledged, changes nothing, and is logged ✓
- AC-18 — a final payment's pending charge request is closed, never delivered ✓

## Design

- Spec: `docs/features/walking-payment-path/spec.md`
- Architecture: `docs/features/walking-payment-path/sad.md`
- Decisions: `docs/features/walking-payment-path/adr/` (ADR-0001 … ADR-0010)
- Data model + migration: `docs/features/walking-payment-path/data-model.md` (migrations `20261123120000`, `20261123120100`, `20261123120200`)
- API: `api/proto/payflow/v1/payment_service.proto`, `docs/features/walking-payment-path/contracts/openapi.yaml`, `contracts/provider.openapi.yaml`
- Test plan: `docs/features/walking-payment-path/test-plan.md`
- Reviews: `docs/features/walking-payment-path/_review/` (2026-11-25 changes requested → 2026-11-26 changes requested → 2026-11-30 **PASS**)

## Tasks (SDD-Task trailers)

| Task | Commit | Subject | AC |
|---|---|---|---|
| T1 | 0ac49ed | promote merchants, payments and jobs migrations | AC-01–04 |
| T3 | 1dbbf21 | payment domain types, statuses, sentinels and validation | AC-02–04b |
| T11 | 3dc6ca3 | provider HTTP client with attempt classification | AC-13, AC-14 |
| T14 | 7d2de69 | mock provider charges, behaviour modes and control routes | AC-13, AC-14 |
| T2 | 027bd76 | merchant seed fixture and testutil fixture helpers | AC-05, AC-06 |
| T15 | 2a38ed8 | mock success notifier and mockprovider wiring | AC-09 |
| T4 | 6e07bd7 | payment create with its charge job and merchant-scoped get | AC-01, AC-06–08, AC-15 |
| T6 | 67acd75 | PaymentService proto, merchant lookup and merchant interceptor | AC-05 |
| T12 | f141d1d | worker job queue SQL — claim, reschedule, close | AC-13, AC-18 |
| T5 | 6d5b7b0 | conditional final-outcome update and set-if-empty provider reference | AC-10, AC-12, AC-12b, AC-14, AC-16 |
| T7 | 4dfb33f | CreatePayment RPC with INVALID_PAYMENT violations and TRY_AGAIN | AC-01–04b, AC-15 |
| T8 | d20d0d1 | GetPayment RPC with a byte-identical PAYMENT_NOT_FOUND | AC-05–08 |
| T9 | dc4e2ef | webhook package — parse, apply or ignore provider notifications | AC-09, AC-11, AC-12, AC-16, AC-17 |
| T10 | 8fa614d | POST /v1/provider-notifications — 204 recorded or ignored, 503 not recorded | AC-09, AC-09b |
| T13 | 3ae13b0 | worker loop — skip final payments, deliver, record acceptance, retry | AC-13, AC-14, AC-18 |
| T16 | b2fcf51 | wire cmd/api and cmd/worker with the new services and worker settings | AC-01, AC-09 |
| T17 | 8cfccb3 | local-only compose stack with seed job and provider/notify URLs | AC-09 |
| T18 | 142eb8a | e2e harness, make test-e2e + CI job, walking-path scenario | AC-01, AC-07, AC-09 |
| T12 | ea7b6cd | count the retry delay from the end of the attempt | AC-13 |
| T19 | b6e89dd | e2e provider-outage shapes and charge-once after a lost acceptance | AC-13, AC-14 |
| T20 | ba31e5f | e2e notification rules and p95 latency | AC-11, AC-12, AC-16, AC-17 |
| T21 | 23f5768 | reschedule a job whose attempt failed after the provider call | AC-13 |
| T22 | f2cf2a8 | reject NUL in order_id; a database rejection is non-retryable | AC-04, AC-15 |
| T23 | 2c3ed99 | release hang-mode requests when the mock provider shuts down | — |
| T24 | b88ca68 | e2e retry-gap upper bound, own compose project, latency on schedule, CI layer cache | AC-13 |
| T25 | cf7267d | sync the retry formula, mock modes and test-e2e command | AC-13 |
| T26 | bf5dd98 | guard the post-failure reschedule and test its failure branches | AC-13 |
| T27 | 1936f6f | a hang-mode charge released on shutdown gets no reply | — |
| T28 | dfa07e5 | clear a leftover e2e stack before the port probe; bound every docker call | — |
| T29 | 4b2f015 | keep the nightly run out of the push group; latency job keeps diagnostics | — |
| T30 | 3806371 | NUL rule in the order_id contract, post-failure retry in SAD and ADR-0004 | AC-04, AC-13 |

## Verification

Run locally on 2026-11-30 (Windows 11, Docker 29.9.3) at `a0f06b5`.

- Unit: `go test ./...` — pass.
- Integration: `go test -tags=integration -count=1 ./...` — pass. `internal/merchant` and `internal/payment` failed on the first parallel run at Testcontainers start-up ("rootless Docker is not supported on Windows" / a linker "insufficient system resources"); rerun with `-p 1`, both pass. Host flake, not a code failure.
- Lint + vet: `make lint` — 0 issues; `go vet` plain, `-tags=integration`, `-tags=e2e` — clean.
- E2E: `make test-e2e` — pass (`TestWalkingPath`, `TestNotificationRules` ×4, `TestProviderOutage` drop / unavailable / hang, `TestChargeOnceAfterLostAcceptance`; `TestLatency` is skipped by design and runs on the CI schedule). The first attempt died before any test when the compose `migrate` job exited 1 while lint and a tool build were loading the machine; the stack then came up cleanly by hand and the full rerun passed.
- Ran the feature (compose stack, grpcurl + curl against the live binaries):
  - AC-01/07/09 — created a UAH 1500 payment as merchant A → `PROCESSING` at once; the first read 1.7 s later showed `SUCCEEDED` (the mock's charge and notification were ~1 ms apart); mock `charge_count: 1`.
  - AC-06/08 — merchant B reading A's payment, A reading a random UUID, and A reading `"nope"` all got the identical `NotFound` / `PAYMENT_NOT_FOUND`.
  - AC-05 — no merchant header → `Unauthenticated` / `MERCHANT_UNKNOWN`.
  - AC-02/03/04/04b — amount 0, currency `uah`, order id of spaces → one `InvalidArgument` / `INVALID_PAYMENT` with three field violations (amount, currency, order_id).
  - AC-13/14 — mock set to `unavailable`, created an EUR payment: `PROCESSING` at 3, 6 and 9 s; the mock saw 6 deliveries ~2.04 s apart, all with the same `job_id`, and charged nothing; mock back to `notify` → the 7th delivery was accepted, the payment became `SUCCEEDED`, `charge_count: 1`, one provider reference.
  - AC-12 — a `declined` notification for that succeeded payment → 204, status stays `SUCCEEDED`, log `reason=already_final`.
  - AC-11 — notification for an unknown well-formed id → 204, log `reason=unknown_payment`.
  - AC-17 — `{"payment_id":"zzz","outcome":"maybe"}` → 204, log `reason=malformed`.

## Operational notes

- Migration: adds `create_merchants`, `create_payments`, `create_jobs` (goose, embedded). Run `make migrate-up` (or the compose `migrate` job) on deploy; roll back with `make migrate-down` ×3. This drops payment data; there is no deployment with real data yet.
- Seed: two synthetic merchants via `internal/seed/merchants.sql` (compose `seed` job, idempotent).
- Config: new `PAYFLOW_PROVIDER_URL` (required), `PAYFLOW_PROVIDER_TIMEOUT`, `PAYFLOW_WORKER_POLL_INTERVAL`, `PAYFLOW_WORKER_RETRY_DELAY`, `PAYFLOW_MOCKPROVIDER_NOTIFY_URL` (required), `PAYFLOW_MOCKPROVIDER_MODE`.
- Local-only: notifications are unsigned and the merchant id is not a secret until steps 3 and 6; compose binds every port to `127.0.0.1`.
- Deferred review items R12–R15 are tracked in spec §8 with owner and due point.

🤖 Generated with [Claude Code](https://claude.com/claude-code)
