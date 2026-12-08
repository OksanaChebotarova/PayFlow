# PayFlow — spikes

Source: [`idea-brief.md`](./idea-brief.md). Each spike is 1–2 evenings. **Done = its test is green**, and a
done spike is not reopened (guard against rewriting toward an ideal).

## Decisions from the interview

| Topic | Decision |
|---|---|
| MVP boundary | Full payment path + exactly one end-to-end failure scenario. Everything else is Advanced. |
| Provider timeout | Payment goes to `unknown`; a status-check job polls the provider with back-off. A webhook may also close it — first final result wins. |
| Checks exhausted | Stays `unknown`, flagged for manual review. Never auto-`failed`. A late webhook can still close it. |
| Duplicate purchase | Guarded by `order_id`: partial unique index on `(merchant_id, order_id)` over active statuses (`processing`, `unknown`). New payment allowed only after `failed` / `declined`. |
| Webhook ordering | State machine (allowed transitions, finals are terminal) **and** event version — stale events are dropped. Applied as one conditional `UPDATE … WHERE status IN (…) AND version < $new`. |
| Merchant identity | One API key per merchant, stored as a hash; every query scoped by `merchant_id`. |
| Demo | Integration test in CI (Testcontainers) + `make chaos`. |
| Build order | Walking skeleton first, then one invariant + its test per spike. |

## Spikes

| # | Spike | Done when |
|---|---|---|
| **S0** | Repo skeleton: Go module, chi, Docker Compose with PostgreSQL, goose migrations, GitHub Actions, Testcontainers helper | CI is green; one test talks to a real database |
| **S1** | Walking skeleton: `POST /payments` (payment + job in one transaction), `GET /payments/{id}`, one worker using `FOR UPDATE SKIP LOCKED`, mock provider that always succeeds, webhook without signature | E2E test: POST → … → `succeeded` |
| **S2** | Merchants + API keys: auth middleware, hashed key, `merchant_id` scoping | Merchant A gets 404 for merchant B's payment |
| **S3** | Idempotency: unique `(merchant_id, idempotency_key)` + request-body hash | Same key → same response; different params → 409; 50 concurrent requests → 1 payment |
| **S4** | `order_id` guard: partial unique index over active statuses | New key while `processing` → 409; after `failed` a new payment is allowed |
| **S5** | State machine + hardened webhooks: conditional update, event version, HMAC signature, processed `event_id` table | Duplicate, stale and badly-signed webhooks do not change state |
| **S6** | Honest mock + `unknown`: decline / timeout / delayed / «timeout but charged» scenarios, status endpoint, back-off checks, manual-review flag | Timeout → `unknown` → status check → final state |
| **S7** | Robust worker: lease (`locked_until`) instead of holding a row lock across the HTTP call, retries with back-off, worker pool, graceful shutdown | Worker killed mid-job → job is picked up again, business effect happens once |
| **S8** | The headline failure test: timeout + worker crash + duplicate webhook in one scenario | Green in CI |
| **S9** | `make chaos`, README with a failure table, ADRs, diagram | Demo runs end-to-end in ~2 minutes |

**Key design decision in S7 (write an ADR):** holding the row lock while calling the provider is simpler but
keeps a DB connection and transaction open during a slow external call. A lease column releases the
transaction and lets a crashed worker's job be reclaimed after expiry. Recommended: lease.

## Advanced (not in MVP)

Second provider, refunds, ledger, merchant webhooks, reconciliation, rate limiting, metrics, tracing, load testing.
