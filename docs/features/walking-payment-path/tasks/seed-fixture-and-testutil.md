---
id: T2
title: "Add the merchant seed fixture and the testutil fixture helpers"
layer: "infra"
deps: ["T1"]
blocks: ["T4", "T6", "T12", "T17"]
acs: ["AC-05", "AC-06"]
files_hint: ["internal/seed/", "internal/testutil/"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "todo"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T2 — Add the merchant seed fixture and the testutil fixture helpers

## Place in the sequence

- **Blocked by:** T1 — Promote the staged migrations · **Blocks:** T4 — Payment create and get, T6 — Merchant API contract and interceptor, T12 — Worker job-queue SQL, T17 — Compose stack · **Wave:** 2 (needs the tables).
- **Lane:** own lane (`internal/seed/`, `internal/testutil/`).

## Why (user story)

> **As a** Merchant
> **I want** to read the current status of my payment by its id
> **So that** I learn the final outcome
>
> — `spec.md §4, US-02, verbatim` · full text: [spec.md](../spec.md)

Every integration and end-to-end test needs the two pre-provisioned merchants that make isolation testable; this task provides them and the builders other tests use.

## Inlined context

> Here, every request carries a merchant identifier, which is checked against the pre-provisioned merchants. There are at least two of them, so isolation between merchants is tested in this step.
>
> — `spec.md §3, Non-goals «Real merchant authentication», abridged` · full text: [spec.md](../spec.md)

> **Chosen:** Option 1 [seed fixture, not a migration]. Demo, end-to-end and integration tests all see the same merchants, while the shipped schema stays free of fixture data. Step 3 adds API keys by changing the seed, not by writing a down-migration for rows.
>
> — `adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md §Decision outcome, abridged` · full text: [ADR-0010](../adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md)

> - **Seed fixture** — staged at `seed/merchants.sql`, proposed home `internal/seed/merchants.sql` with a tiny `internal/seed` package exposing `seed.FS` (embed, mirroring `migrations.FS`, no build tag). It is applied by the compose one-shot `seed` job (after `migrate`, SAD §7) and by `internal/testutil`. It inserts two merchants with `ON CONFLICT (id) DO NOTHING` (idempotent, verified by running it twice):
>   - `01900000-0000-7000-8000-00000000000a` — `Test Merchant A`
>   - `01900000-0000-7000-8000-00000000000b` — `Test Merchant B`
> - **Go helpers in `internal/testutil`** (integration build tag, written by `implement` per the repo's test-first rule):
>   - `MerchantA`, `MerchantB` — `uuid.UUID` constants equal to the seed ids, so tests never hard-code strings.
>   - `SeedMerchants(t, pool)` — applies `seed.FS`. `NewPostgres` calls it after `MigrateUp` so every integration test sees both merchants (ADR-0010).
>   - `InsertPayment(t, pool, PaymentFixture{…})` — builder with defaults `merchant = MerchantA`, `amount = 1000`, `currency = "UAH"`, `order_id = "order-<uuidv7>"`, `status = "processing"`, no provider reference. Overrides set a final status or a provider reference directly for the AC-12 / AC-18 setups.
>   - `InsertChargeJob(t, pool, paymentID, JobFixture{…})` — defaults `status = "pending"`, `attempts = 0`, `next_attempt_at = now()`. Used for the claim / AC-18 / reschedule integration tests without going through the create service.
>
> — `data-model.md §Test fixtures, verbatim` · full text: [data-model.md](../data-model.md)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([data-model.md](../data-model.md) · [adr/](../adr/)) and follow it. Do not guess.

## Data delta

No DB changes. (Inserts fixture rows into `merchants (id, name)` only; the seed is not a migration.)

— `seed/merchants.sql`, staged fixture · full text: [seed/merchants.sql](../seed/merchants.sql)

## API contract

Internal — no API surface.

## Acceptance criteria

### AC-05 — authorization (fixture: the set of recognised merchants)

> **Given** a request that carries no merchant identifier, or one that matches no pre-provisioned merchant
> **When** it asks to create a payment or to read one
> **Then** the system refuses it, records nothing and reveals nothing about any payment
>
> — `spec.md §5, AC-05, verbatim` · full text: [spec.md](../spec.md)

### AC-06 — authorization (fixture: two merchants to isolate)

> **Given** merchant A and a payment that belongs to merchant B
> **When** merchant A reads that payment by its id
> **Then** merchant A gets exactly the same answer as for a payment that does not exist — the other merchant's payment is never revealed
>
> — `spec.md §5, AC-06, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Failing test first: extend `internal/testutil/smoke_test.go` — after `NewPostgres`, `merchants` holds exactly the two seed rows; `SeedMerchants` run twice still yields two rows; `InsertPayment` / `InsertChargeJob` defaults round-trip.
- [ ] `internal/seed/merchants.sql` — move the staged `seed/merchants.sql` body here (drop the STAGED header).
- [ ] `internal/seed/seed.go` — `//go:embed merchants.sql` → `var FS embed.FS`; no build tag.
- [ ] `internal/testutil/fixtures.go` (`//go:build integration`) — `MerchantA`, `MerchantB`, `SeedMerchants`, `PaymentFixture` + `InsertPayment`, `JobFixture` + `InsertChargeJob` (UUIDv7 ids via `uuid.NewV7()`).
- [ ] `internal/testutil/postgres.go` — `NewPostgres` calls `SeedMerchants` after `MigrateUp`.

## Edge cases

| Case | Behaviour |
|---|---|
| Seed applied twice | Still exactly two merchants (`ON CONFLICT (id) DO NOTHING`) |
| `InsertPayment` with a final status override | Row inserted directly in that status (for AC-12 / AC-18 setups) |
| Fixture data | Synthetic only, no e-mails/phones (PII-free) |

## Definition of Done

- [ ] `make test-integration` passes with the extended smoke test; every integration DB has both merchants.
- [ ] `go build ./...` / `make test` unaffected (no Docker needed for `internal/seed`).
- [ ] every Hard Rule inlined above still holds (merchant rows never in a migration)
- [ ] lint + vet clean
