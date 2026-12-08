---
id: T17
title: "Make the compose stack local-only, add the seed job and the provider/notify URLs"
layer: "wiring"
deps: ["T2", "T15", "T16"]
blocks: ["T18"]
acs: ["AC-09"]
files_hint: ["docker-compose.yml"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "S"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T17 — Make the compose stack local-only, add the seed job and the provider/notify URLs

## Place in the sequence

- **Blocked by:** T2 — Seed fixture, T15 — Mock notifier and wiring, T16 — api and worker wiring · **Blocks:** T18 — E2E harness and walking path · **Wave:** 8.
- **Lane:** own lane (`docker-compose.yml`).

## Why (user story)

> **As a** Provider
> **I want** to notify PayFlow of a charge's outcome for a payment id and have every notification acknowledged once PayFlow has recorded its effect
> **So that** I stop delivering what PayFlow has and redeliver what it could not record, and the payment reflects the outcome
>
> — `spec.md §4, US-03, verbatim` · full text: [spec.md](../spec.md)

This task makes `docker compose up --build` run the whole path — and only on loopback, the condition that makes this step's security debt tolerable.

## Inlined context

> **Hard rule — Local-only until roadmap steps 3 and 6.** The stack runs only on the developer's machine and in CI. This is the condition under which the spec's accepted security debt (non-secret merchant identifier, unsigned provider notifications) is tolerable, so this step enforces it in configuration: it changes `docker-compose.yml` so that every published port is bound to `127.0.0.1`.
>
> — `sad.md §2, Organisational, abridged` · full text: [sad.md](../sad.md)

> `docker-compose.yml`: `postgres` (17.6), a one-shot `migrate` job, a new one-shot `seed` job that inserts the pre-provisioned merchants (ADR-0010), then one replica each of `api`, `worker` and `mockprovider`. [...] (`127.0.0.1:9090:9090`, `127.0.0.1:8080:8080`, `127.0.0.1:8081:8081`, `127.0.0.1:5432:5432`) [...] Inside the compose network the services reach each other by service name.
>
> — `sad.md §7, Deployment view, abridged` · full text: [sad.md](../sad.md)

> worker `PAYFLOW_PROVIDER_URL` (compose: `http://mockprovider:8081`); mockprovider `PAYFLOW_MOCKPROVIDER_NOTIFY_URL` (compose: the api's notification route on `http://api:8080`).
>
> — `sad.md §7, New configuration, abridged` · full text: [sad.md](../sad.md)

> R11 — Outages are simulated with modes, not restarts (ADR-0007); no restart policy for the mock in compose.
>
> — `sad.md §11, R11, abridged` · full text: [sad.md](../sad.md)

**Fallback:** insufficient or contradicted by the code → read [sad.md](../sad.md) §7 and [ADR-0010](../adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md) in full and follow them. Do not guess.

## Data delta

No DB changes. (The `seed` job applies `internal/seed/merchants.sql` — two merchant rows, idempotent.)

## API contract

Internal — no API surface. (Published ports: `127.0.0.1:9090`, `127.0.0.1:8080`, `127.0.0.1:8081`, `127.0.0.1:5432`.)

## Acceptance criteria

### AC-09 — cross-context

> **Given** a processing payment whose charge request the provider accepted
> **When** the provider notifies a successful charge for that payment id
> **Then** the payment becomes succeeded, the provider's notification is acknowledged only after that status is recorded, and the merchant's next read shows succeeded — within 5 seconds of the merchant's create being acknowledged, on every run
>
> — `spec.md §5, AC-09, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Prefix every published port with `127.0.0.1:`.
- [ ] Add `seed` — one-shot, `depends_on: migrate: service_completed_successfully`; e.g. `postgres:17.6-alpine` running `psql -v ON_ERROR_STOP=1 -f /seed/merchants.sql` with `./internal/seed` mounted read-only (image pinned with the others).
- [ ] `api` and `worker` depend on `seed` completing; `worker` env `PAYFLOW_PROVIDER_URL=http://mockprovider:8081`; `mockprovider` env `PAYFLOW_MOCKPROVIDER_NOTIFY_URL=http://api:8080/v1/provider-notifications`, `PAYFLOW_MOCKPROVIDER_MODE=notify`; no `restart:` on the mock.
- [ ] Manual smoke: `docker compose up --build`, `grpcurl -plaintext -H 'x-payflow-merchant-id: 01900000-0000-7000-8000-00000000000a' -d '{"amount":1000,"currency":"UAH","order_id":"o-1"}' 127.0.0.1:9090 payflow.v1.PaymentService/CreatePayment`, then `GetPayment` shows `SUCCEEDED`.

## Edge cases

| Case | Behaviour |
|---|---|
| `docker compose up` twice on the same volume | `seed` idempotent; still two merchants |
| Port probed from another host interface | Not reachable (bound to loopback) |
| `docker compose config` | Valid; every port starts with `127.0.0.1:` |

## Definition of Done

- [ ] `docker compose config` validates; `docker compose up --build` brings the stack up and the manual smoke shows a payment reaching `SUCCEEDED`.
- [ ] every Hard Rule inlined above still holds (loopback-only ports; seed rows not in migrations)
- [ ] lint + vet clean
