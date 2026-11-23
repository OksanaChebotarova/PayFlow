---
id: T1
title: "Promote the staged merchants, payments and jobs migrations into live goose files"
layer: "migration"
deps: []
blocks: ["T2"]
acs: ["AC-01", "AC-02", "AC-03", "AC-04"]
files_hint: ["docs/features/walking-payment-path/migrations/01_create_merchants.up.sql", "docs/features/walking-payment-path/migrations/01_create_merchants.down.sql", "docs/features/walking-payment-path/migrations/02_create_payments.up.sql", "docs/features/walking-payment-path/migrations/02_create_payments.down.sql", "docs/features/walking-payment-path/migrations/03_create_jobs.up.sql", "docs/features/walking-payment-path/migrations/03_create_jobs.down.sql"]
owner: "Ksym Owly"
estimate: "S"
context_budget: "M"
status: "done"
---

<!-- Self-contained task. Every inlined chunk carries a provenance signature; the source always wins.
To the executing agent: work from what is inlined here. If a slice is insufficient, ambiguous, or
contradicts the code in front of you, open the named file and follow it. Do not invent the missing part. -->

# T1 — Promote the staged merchants, payments and jobs migrations into live goose files

## Place in the sequence

- **Blocked by:** — · **Blocks:** T2 — Seed fixture and testutil helpers · **Wave:** 1 (no deps; starts together with T3, T11, T14).
- **Lane:** `layer: migration` is always serialized by `implement`; own lane otherwise.

## Why (user story)

> **As a** Merchant
> **I want** to ask PayFlow to collect an amount in a supported currency for one of my orders
> **So that** I get a payment id and know the charge is under way without waiting for the provider
>
> — `spec.md §4, US-01, verbatim` · full text: [spec.md](../spec.md)

This task creates the three tables every later task reads and writes, with the invariants as DB constraints.

## Inlined context

> Invariants are DB constraints (CHECK, unique / partial unique indexes, FK), never only Go checks. Map violations with `postgres.IsUniqueViolation` / `IsCheckViolation` to the domain's sentinel errors. No stored procedures. IDs are UUIDv7 generated in Go (`uuid.NewV7()`), stored as `uuid`.
>
> — `CLAUDE.md §Persistence (ADR-0003), verbatim` · full text: [CLAUDE.md](../../../../CLAUDE.md)

> goose SQL files in `migrations/`, timestamped versions: `goose -dir migrations create <name> sql`. Each file has `-- +goose Up` and `-- +goose Down`; the down must revert the up. Migrations are embedded (`migrations.FS`) and applied by `internal/testutil` for every integration test.
>
> — `CLAUDE.md §Migrations (ADR-0003), verbatim` · full text: [CLAUDE.md](../../../../CLAUDE.md)

> The schema is greenfield: three tables, all new. [...] IDs are UUIDv7 generated in Go and stored as `uuid` with no DB default. [...] There are no triggers and no stored procedures. Timestamps are `timestamptz` computed by the database. [...] constraints are named explicitly `<table>_<column>_{pkey|fkey|key|check}` / `<table>_<purpose>_idx` so that `postgres.IsUniqueViolation` / `IsCheckViolation` callers and tests can match on a stable name.
>
> — `data-model.md §intro, abridged` · full text: [data-model.md](../data-model.md)

> **Staged migrations:** `migrations/` (01 merchants, 02 payments, 03 jobs). They are **not** in the live `migrations/` tree yet; `implement` promotes them. [...] Rows are NOT inserted here: pre-provisioned merchants come from the seed fixture (feature ADR-0010).
>
> — `data-model.md §header` + `migrations/01_create_merchants.up.sql` header, abridged · full text: [data-model.md](../data-model.md)

**Fallback:** insufficient or contradicted by the code → read the named file in full
([spec.md](../spec.md) · [sad.md](../sad.md) · [data-model.md](../data-model.md) · [adr/](../adr/)) and follow it. Do not guess.

## Data delta

Three new tables, copied as-is from the staged SQL (no edits to the DDL):

| Table | Key columns / constraints | Change |
|---|---|---|
| `merchants` | `id uuid` PK `merchants_pkey`; `name text NOT NULL` CHECK `merchants_name_check (btrim(name) <> '')`; `created_at timestamptz NOT NULL DEFAULT now()` | added |
| `payments` | `id uuid` PK; `merchant_id uuid NOT NULL` FK `payments_merchant_id_fkey`; `amount bigint` CHECK `BETWEEN 1 AND 99999999999`; `currency text` CHECK `IN ('UAH','USD','EUR')`; `order_id text` CHECK `char_length(order_id) BETWEEN 1 AND 64 AND order_id ~ '[^[:space:]]'`; `status text` CHECK five values, no default; `provider_reference text NULL` CHECK `IS NULL OR <> ''`; `created_at`, `updated_at` `DEFAULT now()`; index `payments_merchant_id_idx` | added |
| `jobs` | `id uuid` PK; `kind text` CHECK `IN ('charge')`; `payment_id uuid` FK `jobs_payment_id_fkey`; UNIQUE `jobs_payment_id_kind_key (payment_id, kind)`; `status text` CHECK `IN ('pending','delivered','skipped','refused')`, no default; `attempts integer NOT NULL DEFAULT 0` CHECK `>= 0`; `next_attempt_at timestamptz NOT NULL DEFAULT now()`; partial index `jobs_due_idx (kind, next_attempt_at) WHERE status = 'pending'` | added |

— `data-model.md §Entities (merchants, payments, jobs) + §Indexes, abridged` · full text: [data-model.md](../data-model.md)

Staged pairs (source): `docs/features/walking-payment-path/migrations/01_create_merchants.{up,down}.sql`, `02_create_payments.{up,down}.sql`, `03_create_jobs.{up,down}.sql`.

## API contract

Internal — no API surface.

## Acceptance criteria

### AC-01 — happy path (schema support: one charge job per payment)

> **Given** a recognised merchant sends an amount above zero in a supported currency with an order id
> **When** the merchant creates the payment
> **Then** the system records a new payment in status processing, returns its payment id and status at once, and schedules exactly one pending charge request for it
>
> — `spec.md §5, AC-01, verbatim` · full text: [spec.md](../spec.md)

### AC-02 — error (CHECK backstop)

> **Given** a recognised merchant
> **When** it creates a payment whose amount, a whole number of minor units, is zero, negative or above 99 999 999 999
> **Then** nothing is created and the merchant is told the amount must be a whole number of minor units from 1 to 99 999 999 999
>
> — `spec.md §5, AC-02, verbatim` · full text: [spec.md](../spec.md)

### AC-03 — error (CHECK backstop)

> **Given** a recognised merchant
> **When** it creates a payment in a currency outside the supported set, which is exactly UAH, USD or EUR in upper case (so "uah" is outside it)
> **Then** nothing is created and the merchant is told the currency must be one of the supported currencies, which are named
>
> — `spec.md §5, AC-03, verbatim` · full text: [spec.md](../spec.md)

### AC-04 — error (CHECK backstop)

> **Given** a recognised merchant
> **When** it creates a payment with an order id that is empty, made only of whitespace, or longer than 64 characters (counted as Unicode characters, not bytes)
> **Then** nothing is created and the merchant is told the order id is required and may be at most 64 characters; an accepted order id is stored exactly as sent
>
> — `spec.md §5, AC-04, verbatim` · full text: [spec.md](../spec.md)

## Checklist

- [ ] Write a failing integration test first (`migrations/schema_test.go` or `internal/testutil`, `//go:build integration`): after `testutil.NewPostgres`, the three tables exist; inserting `amount = 0`, `currency = 'uah'`, a 65-code-point `order_id` and a second `charge` job for one payment each fail with the named constraint (`postgres.IsCheckViolation` / `IsUniqueViolation`); a 64-Cyrillic-character `order_id` is accepted.
- [ ] `goose -dir migrations create create_merchants sql` (then `create_payments`, `create_jobs`) — three timestamped files after `20261113120000_init.sql`, in order 01 → 02 → 03.
- [ ] Each live file = the staged `.up.sql` body under `-- +goose Up` + the staged `.down.sql` body under `-- +goose Down` (goose keeps both directions in one file).
- [ ] Do not change the DDL; drop only the "STAGED" header comments.
- [ ] `make migrate-up`, `make migrate-down` ×3, `make migrate-up` on the compose PostgreSQL — clean both ways.

## Edge cases

| Case | Behaviour |
|---|---|
| Down applied in reverse order (03 → 02 → 01) | Each drops only its own objects; FKs never block (jobs dropped before payments, payments before merchants) |
| `order_id` of 64 Cyrillic characters (128 bytes) | Accepted — `char_length` counts code points |
| Order id of only ASCII spaces | Rejected by `payments_order_id_check` |
| `status` / job `status` omitted on INSERT | Fails NOT NULL — no default by design; the create INSERT states it |

## Definition of Done

- [ ] Staged migrations are promoted to live `migrations/`, then apply and revert cleanly (`make migrate-up` / `make migrate-down`).
- [ ] Constraint integration test passes under `make test-integration`; constraint names match the data-model exactly.
- [ ] every Hard Rule inlined above still holds (no triggers, no stored procedures, no seed rows in migrations)
- [ ] lint + vet clean
