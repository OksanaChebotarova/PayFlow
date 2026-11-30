# Changelog — walking-payment-path

## walking-payment-path — a merchant creates a payment and sees it reach `succeeded`, end to end

**What:** A pre-provisioned merchant can now create a payment over gRPC and read it back. A worker
delivers the charge request to the provider, and the provider's notification moves the payment to a
final status (`succeeded`, `declined` or `failed`). The path rests on three rules, each with its own
end-to-end check:

- A provider outage (connection refused, a 5xx, or no reply in time) leaves the payment `processing`.
  The *same* charge request is delivered again after a fixed 2 s delay, with no attempt cap, until the
  provider answers. The merchant never sees a failure caused by the outage.
- A notification for an unknown payment, a malformed one, or one for a payment that is already final
  is acknowledged and changes nothing. Each is logged with a reason (`unknown_payment`, `malformed`,
  `already_final`).
- A charge request delivered more than once never takes money twice. The payment id is the
  provider's deduplication key, so a repeat gets back the original acceptance and provider reference.

Merchant A can never see merchant B's payment: the answer is byte-identical to "no such payment".
An invalid create names every invalid field in one answer.

**Why:** Roadmap steps 3–8 each add one invariant to a payment that must already travel from a
merchant's request to a final status. Before this change nothing reached the provider
([spec](../spec.md) §1–§2). Key decisions:

- the mock provider lives outside PayFlow, behind the provider HTTP contract — [ADR-0001](../adr/0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract.md);
- merchant identity travels in gRPC metadata, resolved by an interceptor — [ADR-0002](../adr/0002-carry-merchant-identity-in-grpc-metadata-resolved-by-an-interceptor.md);
- charge requests are queued in a generic `jobs` table, unique per kind and payment — [ADR-0003](../adr/0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment.md);
- jobs are claimed by short polling with a row lock held across the provider call; a failure after
  the call reschedules in one guarded statement — [ADR-0004](../adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md);
- the first final outcome wins, via one conditional update guarded by `processing` — [ADR-0005](../adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md);
- the payment id is the provider deduplication and correlation key — [ADR-0006](../adr/0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key.md);
- end-to-end tests run against the Docker Compose stack — [ADR-0008](../adr/0008-run-end-to-end-tests-against-the-docker-compose-stack.md);
- merchants are provisioned by a seed fixture, not a migration — [ADR-0010](../adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md).

**How to use:** `docker compose up --build`, then call `payflow.v1.PaymentService` on `localhost:9090`
with the metadata header `x-payflow-merchant-id` set to a seeded merchant
(`01900000-0000-7000-8000-00000000000a` or `…0b`). Contract:
[`payment_service.proto`](../../../../api/proto/payflow/v1/payment_service.proto). Server reflection
is on, so grpcurl works without the proto:

```sh
grpcurl -plaintext -H 'x-payflow-merchant-id: 01900000-0000-7000-8000-00000000000a' \
  -d '{"amount":1500,"currency":"UAH","order_id":"order-1"}' \
  localhost:9090 payflow.v1.PaymentService/CreatePayment
grpcurl -plaintext -H 'x-payflow-merchant-id: 01900000-0000-7000-8000-00000000000a' \
  -d '{"payment_id":"<id>"}' localhost:9090 payflow.v1.PaymentService/GetPayment
```

The provider posts notifications to `POST /v1/provider-notifications` on `:8080`
([openapi.yaml](../contracts/openapi.yaml)). The mock provider's test-only control routes
(`PUT /control/mode`, `GET /control/payments/{id}` on `:8081`) are described in
[provider.openapi.yaml](../contracts/provider.openapi.yaml).

**Operational notes:**
- Migration: adds `20261123120000_create_merchants`, `20261123120100_create_payments` and
  `20261123120200_create_jobs` (goose, embedded). Apply with `make migrate-up` or the compose
  `migrate` job before starting `api` / `worker`. Each has a working `-- +goose Down`.
- Seed: merchants are a fixture (`internal/seed/merchants.sql`, applied by the compose `seed` job,
  idempotent), not part of the migrations. Synthetic merchants only.
- Feature flag / config: new env vars, validated at start-up (fail fast). Worker:
  `PAYFLOW_PROVIDER_URL` (required), `PAYFLOW_PROVIDER_TIMEOUT` (2s),
  `PAYFLOW_WORKER_POLL_INTERVAL` (200ms), `PAYFLOW_WORKER_RETRY_DELAY` (2s). Mock provider:
  `PAYFLOW_MOCKPROVIDER_NOTIFY_URL` (required), `PAYFLOW_MOCKPROVIDER_MODE` (`notify`). See
  [SAD §7](../sad.md).
- **Local-only.** Provider notifications are unsigned and the merchant id is not a secret until
  roadmap steps 3 and 6. Every compose port is bound to `127.0.0.1`; never expose them.
- Rollback: revert the merge, then `make migrate-down` three times (jobs → payments → merchants).
  This drops all payment data; it is acceptable only because no deployment holds real data yet.
- Known debt, deferred with an owner and a due point in [spec §8](../spec.md): R12 (logger
  injection, `merchant_id` on error logs), R13 (lookup failure answers INTERNAL, not TRY_AGAIN),
  R14 (acceptance recorded outside the claim transaction), R15 (acceptance `payment_id` not
  checked).

**Acceptance criteria delivered:** AC-01 – AC-18 including AC-04b, AC-09b, AC-12b
([spec §5](../spec.md)). A payment is created only together with its charge request; the first
final outcome wins and is never overwritten; a final payment is never charged afterwards; a provider
outage ends in `succeeded` with exactly one charge.
