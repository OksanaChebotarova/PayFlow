---
status: Draft
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-22"
feature_size: M
---

# Events — walking-payment-path

This is the async contract for the flows drawn in `sad.md` §6. It covers the `worker` surface, which has no request/response surface of its own. **There is no message bus** (SAD §8 Events: N/A). Two asynchronous hand-offs exist, and neither is a published message on a broker:

1. a **charge request** is handed from the `api` to the `worker` as a row in the `jobs` table (ADR-0003);
2. a **provider notification** is handed from the Provider to the `api` as an HTTP POST (a webhook).

Each hand-off below has a `module.action.vN` name so that later steps can refer to it and version it. The "payload" is the real shape on the wire or in the table, not a broker envelope. The template's `{event_id, event_type, version, occurred_at, data}` envelope is **not used**: nothing publishes envelopes in this step. Roadmap step 6 adds the provider's event id to the notification.

## Channel: `jobs` table, `kind = 'charge'`

- **Producer:** `internal/payment` (`Create`). It inserts the job in the same `postgres.WithTx` as the payment, so a payment never exists without its charge request (AC-15).
- **Consumers:** `internal/worker`. It claims due jobs with `FOR UPDATE SKIP LOCKED` and holds the row lock across the provider call (ADR-0004).
- **Delivery:** at-least-once towards the Provider. The same charge request can be delivered repeatedly, and the Provider deduplicates by payment id (ADR-0006).
- **Ordering:** none per key (there is one job per payment). Claims are taken oldest `next_attempt_at` first.

## Event: `payment.charge_requested.v1`

Materialised as one `jobs` row (data-model.md `jobs`). The worker turns it into the `createCharge` HTTP call in [`provider.openapi.yaml`](provider.openapi.yaml).

```json
{
  "id": "<uuid — jobs.id, the job_id in logs>",
  "kind": "charge",
  "payment_id": "<uuid — jobs.payment_id → payments.id>",
  "status": "pending | delivered | skipped | refused",
  "attempts": "<integer ≥ 0 — jobs.attempts>",
  "next_attempt_at": "<timestamptz — jobs.next_attempt_at, DB clock>"
}
```

- **Required fields:** all of the above (every column is `NOT NULL`).
- **Origin:** sad.md §6 Critical flow 1 ("one transaction inserts payment (processing) and its charge job (due now)"), Critical flow 2, Cross-cutting: provider outage and recovery, repeated delivery after a lost acceptance.
- **Charge payload sent to the Provider:** `{payment_id, amount, currency}`. The worker reads `amount` and `currency` from `payments`, because the job row holds neither.
- **State machine:** `pending` → `delivered` (accepted, first time or a repeat) | `skipped` (payment already final, AC-18) | `refused` (4xx, spec §3). The three closed states are never reopened in this step. A retryable attempt keeps the job `pending`, runs `attempts = attempts + 1`, and sets `next_attempt_at = clock_timestamp() + PAYFLOW_WORKER_RETRY_DELAY` (the delay counts from the end of the attempt, DB clock). An attempt that fails after the provider call (recording the acceptance, closing or committing) is rolled back and then rescheduled the same way by one statement of its own, which touches the job only while it is still `pending`, due and unlocked (`FOR UPDATE SKIP LOCKED`): a job another worker holds or closed, or one already pushed back, is left alone.
- **Backwards-compat policy:** additive only. Step 7 adds `kind = 'status_check'` by replacing `jobs_kind_check`, and step 8 adds lease columns. Neither changes the meaning of an existing column or status value.

## Channel: HTTP `POST /v1/provider-notifications` on the `api`

- **Producer:** the Provider (the mock provider in `notify` mode, or the tests).
- **Consumers:** `internal/httpapi` → `internal/webhook` → `internal/payment.ApplyOutcome`.
- **Delivery:** at-least-once is expected from a real provider. The mock makes exactly one attempt and never redelivers. Redelivery is a test action (AC-09b).
- **Ordering:** none. Concurrent outcomes for one payment are settled by the conditional update guarded by `processing`: the first one recorded wins (ADR-0005, AC-12b).

## Event: `provider.charge_outcome_notified.v1`

The full HTTP contract (every response branch) is `receiveProviderNotification` in [`openapi.yaml`](openapi.yaml).

```json
{
  "payment_id": "<uuid — payments.id>",
  "outcome": "succeeded | declined | failed"
}
```

- **Required fields:** `payment_id`, `outcome`. A body without them is still acknowledged and ignored as malformed (AC-17). Unknown extra fields are ignored.
- **Origin:** sad.md §6 Critical flow 1 ("provider notification (payment id, succeeded) within 1 s of acceptance"), Critical flow 3, Cross-cutting: notification races.
- **Backwards-compat policy:** additive only. Step 6 adds an event id and authenticity data without renaming either field.

## Idempotency & retry

- **Idempotency:**
  - **Charge request:** the payment id is the key across the provider boundary. A repeat delivery takes no money and gets the original acceptance back (ADR-0006, AC-14). A retry reuses the same job and is never a new charge request.
  - **Provider notification:** no event-id deduplication until step 6. A redelivered or late notification is harmless, because the outcome applies only while the payment is `processing`, and a final status never changes (ADR-0005, AC-12).
- **Retry:**
  - **Charge request:** after a retryable attempt (connection failure, 5xx, no reply within `PAYFLOW_PROVIDER_TIMEOUT` = 2 s, or a 2xx without a provider reference), the worker retries after a fixed `PAYFLOW_WORKER_RETRY_DELAY` = 2 s, with **no attempt cap** (spec §6 NFR, AC-13). Capped back-off belongs to step 8.
  - **Provider notification:** PayFlow answers 503 or 500 when it could not record the effect, so the provider redelivers.
- **Dead-letter:** **none in this step** (SAD §6 flags, R8). A charge request that keeps failing is retried every 2 s until the Provider answers, and a growing `attempts` count shows only in the logs. The only terminal states are `refused` and `skipped`. Step 8 owns the cap and any dead-letter handling.

## Schema registry

- Registry: none. The canonical shapes are this file, [`openapi.yaml`](openapi.yaml), [`provider.openapi.yaml`](provider.openapi.yaml), and the staged `migrations/03_create_jobs.up.sql`.
- Validator: none for events (no bus). The HTTP shapes are linted with Spectral (see `api-sync-report.md`).
