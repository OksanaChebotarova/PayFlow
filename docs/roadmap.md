---
status: living
updated_at: "2026-11-30"
---

# Roadmap — PayFlow

> **A decomposition, not a promise.** The overall idea broken into incremental steps: what each
> step is, where it comes from, how big it is — or that nobody has looked at it yet — and in which
> order, and parallel lanes, we walk them. **No dates** (except shipped history), **no scores** —
> order is the prioritization. The *solution* for any step lives in its `docs/features/<slug>/`
> spec, not here.

## Destination

A merchant sends a payment and gets exactly one answer with the correct final status, even when the provider times out, the worker crashes mid-job and the webhook arrives twice — proven by an integration test in CI and a two-minute `make chaos` demo.

## Steps

| # | Step | Source | Size | Status |
|---|---|---|:---:|---|
| 1 | Repo skeleton — Go module, three binaries (api, worker, mockprovider), gRPC contract skeleton, PostgreSQL in Compose, goose migrations, CI, Testcontainers helper; one test talks to a real database → [`features/_scaffold/`](./features/_scaffold/) | `architecture-map.md` §Stack · `spikes.md` §Spikes S0 | S | spec'd |
| 2 | Walking payment path — merchant creates a payment over gRPC, a worker sends it to an always-succeeding mock, the webhook moves it to `succeeded` → [`features/walking-payment-path/`](./features/walking-payment-path/) | `idea-brief.md` §7 Recommendation · `spikes.md` §Spikes S1 | M | shipped |
| 3 | Merchant isolation — API key per merchant (hashed) in gRPC request metadata, checked by a server interceptor; every query scoped by `merchant_id`; merchant A cannot see merchant B's payment | `spikes.md` §Spikes S2 | S | idea |
| 4 | Idempotent payment creation — same key returns the same response, different params get 409, 50 concurrent requests make 1 payment | `spikes.md` §Spikes S3 | S | idea |
| 5 | Duplicate-purchase guard — a second payment for the same `order_id` is refused while one is active, allowed after `failed` / `declined` | `spikes.md` §Spikes S4 | S | idea |
| 6 | Hardened webhooks — duplicate, stale and badly-signed webhooks do not change state | `spikes.md` §Spikes S5 | M | idea |
| 7 | Honest provider + `unknown` — a timed-out payment goes to `unknown` and is closed by status checks or a late webhook, never guessed as failed | `idea-brief.md` §6 Risks · `spikes.md` §Spikes S6 | M | idea |
| 8 | Robust worker — a worker killed mid-job has its job picked up again and the business effect happens once | `spikes.md` §Spikes S7 | M | idea |
| 9 | Headline failure test — timeout + worker crash + duplicate webhook in one scenario, green in CI | `idea-brief.md` §7 Recommendation · `spikes.md` §Spikes S8 | S | idea |
| 10 | Demo and story — `make chaos` runs end-to-end in about two minutes; README with a failure table, ADRs, diagram | `idea-brief.md` §3 Users · `spikes.md` §Spikes S9 | S | idea |

## Not yet specified

Nothing right now — every step can be stated precisely. The open questions below are decisions, not fog.

| Area | What we'd have to learn | Blocks | How it gets sharpened |
|---|---|:---:|---|

## Out of scope

- Holding or splitting money (marketplace / ledger model) — PayFlow orchestrates status, money never passes through it.
- Second provider and smart routing — adds breadth, not depth; the MVP proves reliability against one provider.
- Refunds, voids, merchant-facing webhooks — each is a new flow, deferred to the advanced phase.
- Reconciliation, rate limiting, metrics, tracing, load testing — production polish that does not change the core proof.
- More than one end-to-end failure scenario in the MVP — a second scenario is the scope creep the owner wants to avoid.
- Automatically declaring an unknown payment failed — the system never guesses the outcome of a money movement.

## Open decisions

| # | Question | Type | Owner | Blocks |
|---|---|:---:|:---:|:---:|
| D1 | How many status checks, with what back-off, before an `unknown` payment is flagged for manual review? | grilling | human | 7 |
| D2 | Does the simulated provider answer «payment not found» on a status check, and how is that answer treated? | grilling | human | 7 |
| D3 | Is the README English-only, or bilingual for local recruiters? | grilling | human | 10 |

## Decisions so far

- MVP = full payment path + exactly one end-to-end failure scenario; everything else is Advanced → [`docs/spikes.md`](./spikes.md) (Decisions from the interview)
- Provider timeout → `unknown`, closed by back-off status checks or a webhook; first final result wins → [`docs/spikes.md`](./spikes.md)
- Exhausted checks stay `unknown` and are flagged for manual review, never auto-`failed` → [`docs/spikes.md`](./spikes.md)
- Duplicate purchase guarded by a partial unique index on `(merchant_id, order_id)` over active statuses → [`docs/spikes.md`](./spikes.md)
- Webhook ordering via state machine + event version in one conditional `UPDATE` → [`docs/spikes.md`](./spikes.md)
- One hashed API key per merchant, every query scoped by `merchant_id` → [`docs/spikes.md`](./spikes.md)
- Go + PostgreSQL; package-by-domain with three binaries (api, worker, mockprovider) → [`docs/adr/0001`](./adr/0001-build-on-go-and-postgresql.md) · [`docs/adr/0002`](./adr/0002-organize-code-by-domain-with-three-binaries.md)
- Invariants live in PostgreSQL constraints, orchestration in Go; goose migrations with timestamped versions → [`docs/adr/0003`](./adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
- Merchant API over gRPC (`.proto` + buf), webhooks and health over HTTP via chi; idempotency-key transport left to step 4's design → [`docs/adr/0004`](./adr/0004-serve-merchants-over-grpc-and-webhooks-over-http.md)
- Worker uses a lease (`locked_until`) rather than a row lock held across the provider call — ADR to be written in step 8 → [`docs/spikes.md`](./spikes.md)
- Build order: walking skeleton first, then one invariant + its test per step; a green step is not reopened → [`docs/idea-brief.md`](./idea-brief.md) §6 Risks

## Dependency graph

```mermaid
flowchart LR
  s1["1 · Repo skeleton"] -->|everything builds into the skeleton| s2["2 · Walking payment path"]
  s2 -->|scoping needs payments and endpoints to exist| s3["3 · Merchant isolation"]
  s3 -->|idempotency key is unique per merchant_id| s4["4 · Idempotent creation"]
  s4 -->|«new key while processing → 409» test needs keys| s5["5 · Duplicate-purchase guard"]
  s2 -->|hardens the webhook added in the walking path| s6["6 · Hardened webhooks"]
  s6 -->|«first final result wins» lives in the state machine| s7["7 · Honest provider + unknown"]
  s7 -->|retries need a provider that can fail| s8["8 · Robust worker"]
  s4 -->|«exactly one payment» relies on idempotency| s9["9 · Headline failure test"]
  s6 -->|duplicate webhook must be absorbed| s9
  s7 -->|timeout must land in unknown| s9
  s8 -->|worker crash must be survived| s9
  s9 -->|the demo replays the headline scenario| s10["10 · Demo and story"]
```

## Execution path

Zones come from [`docs/architecture-map.md`](./architecture-map.md) (greenfield bootstrap): every path is `(new)` until the scaffold lands. Migrations use timestamped goose versions, so parallel lanes never take the same number.

| Wave | Steps | Zone per step (why parallel-safe) | Unlocks |
|:---:|---|---|---|
| 1 | 1 | repo root, `cmd/`, `api/proto/`, `gen/`, `internal/config/`, `internal/platform/postgres/`, `internal/testutil/`, `migrations/`, `.github/` (new) | 2 |
| 2 | 2 | `internal/payment/`, `internal/worker/`, `internal/webhook/`, `internal/provider/`, `internal/mockprovider/`, `internal/grpcapi/`, `internal/httpapi/`, `api/proto/payflow/v1/` (new) | 3, 6 |
| 3 | 3 ∥ 6 | 3: `internal/merchant/` + auth interceptor in `internal/grpcapi/` (new) · 6: `internal/webhook/` + `internal/httpapi/` (new) — disjoint modules; both touch `internal/payment/repository.go` lightly (scoping vs conditional update), small merge risk accepted | 4, 7 |
| 4 | 4 ∥ 7 | 4: create path in `internal/payment/` + `internal/grpcapi/` (new) · 7: `internal/mockprovider/`, `internal/provider/`, status checks in `internal/worker/` (new) — disjoint; both may edit `api/proto/payflow/v1/`: whichever merges second re-runs `buf generate` instead of hand-merging `gen/` | 5, 8 |
| 5 | 5 ∥ 8 | 5: create path in `internal/payment/` + index migration (new) · 8: `internal/worker/` runtime (new) — disjoint | 9 |
| 6 | 9 | `test/e2e/` (new) | 10 |
| 7 | 10 | `Makefile`, `README.md`, `docs/` (new) | — |

## Shipped

| Step | Shipped | Link |
|---|---|---|
| 2 · Walking payment path | 2026-11-30 | [changelog](./features/walking-payment-path/_ship/changelog.md) · [PR #1](https://github.com/OksanaChebotarova/PayFlow/pull/1) |
