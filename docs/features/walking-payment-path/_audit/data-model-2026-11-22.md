# Audit — data-model — walking-payment-path — 2026-11-22

**Mode:** greenfield (three new tables, no existing schema). **Size / route:** M / standard (from `.size` / `.route`). **Surfaces:** `[backend-service, worker]` (from `sad.md` frontmatter).

> **Migrations are staged. They are not yet in the live `migrations/` tree; `implement` promotes them.**

## Staged files

| Ordinal | Up | Down | Creates |
|---|---|---|---|
| 01 | `docs/features/walking-payment-path/migrations/01_create_merchants.up.sql` | `…/01_create_merchants.down.sql` | `merchants` |
| 02 | `docs/features/walking-payment-path/migrations/02_create_payments.up.sql` | `…/02_create_payments.down.sql` | `payments`, `payments_merchant_id_idx` |
| 03 | `docs/features/walking-payment-path/migrations/03_create_jobs.up.sql` | `…/03_create_jobs.down.sql` | `jobs`, `jobs_due_idx` |

Seed fixture (not a migration, ADR-0010): `docs/features/walking-payment-path/seed/merchants.sql` → proposed home `internal/seed/merchants.sql` + `internal/seed` (`seed.FS`).

## Promote-time convention hint

- The repo uses **goose with timestamped versions** and **one file per migration** holding both `-- +goose Up` and `-- +goose Down` (`migrations/20261113120000_init.sql`; repo ADR-0003; `migrations.FS` embeds `*.sql`).
- At promotion, `implement` concatenates each staged pair (the `.up.sql` already carries `-- +goose Up`, the `.down.sql` carries `-- +goose Down`) into **one** file `migrations/<YYYYMMDDHHMMSS>_create_<entity>.sql`. It assigns three strictly increasing timestamps in ordinal order (01 → 02 → 03), all later than the latest file in `migrations/` at that moment (today `20261113120000`), and it drops the leading "STAGED" comment line.
- goose wraps each file in a transaction. Nothing here needs `-- +goose NO TRANSACTION`: every object is new, so no `CREATE INDEX CONCURRENTLY` is required.
- The seed fixture also needs a compose one-shot `seed` service (after `migrate`, before `api` / `worker`) and a `testutil.SeedMerchants` call in `NewPostgres` (SAD §7, ADR-0010).

## Verification run (offline, throwaway `postgres:17.6-alpine` container)

- Up 01→03 applied twice: second pass a no-op (idempotent). Down 03→01 applied twice: clean, then idempotent. Re-up after down: OK.
- Seed applied twice → 2 merchants (idempotent).
- Constraint probes: second `charge` job for one payment → `jobs_payment_id_kind_key`. Amount 0 and 100 000 000 000 → `payments_amount_check`. `uah` → `payments_currency_check`. Whitespace-only and 65-character order ids → `payments_order_id_check`. Status `pending` → `payments_status_check`. Unknown merchant → `payments_merchant_id_fkey`. 64 Cyrillic characters plus the maximum amount → accepted.
- Predicates: outcome UPDATE guarded by `processing` → 1 row then 0 (ADR-0005). Set-if-empty provider reference → 1 row then 0 (AC-14).
- Plans: claim → `Limit → LockRows → Index Scan using jobs_due_idx`. Merchant read → `payments_pkey`. Jobs by payment → `jobs_payment_id_kind_key`. Payments by merchant → `payments_merchant_id_idx`.
- Whitespace sets: PostgreSQL `[[:space:]]` on this image is a strict subset of Go `unicode.IsSpace` (it lacks U+00A0, U+1680, U+2007, U+202F), so the order-id CHECK can never reject a Go-valid value.
- Not run: goose itself on the promoted single-file form. The annotations follow the existing baseline file. `make test-integration` covers it once promoted.

## Self-check (4 mandatory)

| Check | Result |
|---|---|
| Naming matches repo convention | PASS — plural `snake_case` tables `merchants` / `payments` / `jobs` as named in the architecture map and SAD §5; explicit `<table>_<col>_{pkey,fkey,key,check}` / `_idx` constraint names |
| Down reversibility | PASS — every `CREATE TABLE` has a `DROP TABLE`, every `CREATE INDEX` a `DROP INDEX`; PK/UNIQUE/CHECK/FK go with their table; verified by apply → revert → re-apply |
| FK indexes | PASS — `payments.merchant_id` → `payments_merchant_id_idx`; `jobs.payment_id` → leading column of `jobs_payment_id_kind_key` |
| Convention adherence | PASS with three flagged deviations (below) |

Drift detection (step 11) ran as a structural self-check: **no domain layer exists yet**, because `internal/payment`, `internal/merchant`, `internal/worker` and `internal/webhook` are not in the repo. There is nothing to compare, so no drift was found and no `_drift/` files were written. The struct ↔ column check moves to `review`.

## Convention deviations (deliberate, flagged)

1. **Unique column order.** Feature ADR-0003 writes `UNIQUE (kind, payment_id)`. The staged constraint is `UNIQUE (payment_id, kind)` (`jobs_payment_id_kind_key`). Uniqueness is identical either way. With `payment_id` leading, the same index also covers the FK, which saves a separate `jobs (payment_id)` index. ADR-0003 explicitly left "exact columns, indexes" to this stage. No ADR change is needed, but the deviation is noted for the reviewer.
2. **Staged as an `.up.sql` / `.down.sql` pair, not as goose's single file.** This is the skill's staging mechanic. Promotion concatenates each pair into the repo's single-file goose form (see the hint above).
3. **One index without a read query.** `payments_merchant_id_idx` exists only for FK hygiene (the mandatory FK-index rule). Steps 4/5 are expected to add a `(merchant_id, …)` unique index, which makes it redundant. Drop it then.

## Choices derived from the architecture (no user question needed)

- PK: UUIDv7 generated in Go, `uuid`, no DB default (repo ADR-0003, SAD §8).
- Constraints: CHECK / UNIQUE / FK / NOT NULL for every rule in SAD §8 Validation. No triggers, no stored procedures (repo ADR-0003).
- Audit columns: `created_at` + `updated_at` on `payments` and `jobs` (SAD §8 Time), each set with `now()` in SQL. `merchants` has `created_at` only, because nothing updates a merchant in this step.
- Status columns: plain `text` + CHECK, no PostgreSQL `ENUM`. Step 7 adds kinds and steps may add statuses by replacing a CHECK, which is a simpler change than `ALTER TYPE … ADD VALUE`.
- Deletes: none in this step. Default `NO ACTION` FKs, no soft delete.
- Aggregate roots: Merchant (root); Payment (root) owning its charge job, with the job queue mechanics in `internal/worker`. Taken from SAD §5 "Who owns which table".

## Breaking-change decompositions

None. Every table is new.

## `<!-- TBD -->` and open items

- No `<!-- TBD -->` in `data-model.md`.
- Seed file location (`internal/seed/`) is a proposal. ADR-0010 leaves the final placement and mechanism (psql one-shot vs Go command) to `data-model` + `tasks`, so `tasks` confirms it.

## Next stage

`/sdd:api walking-payment-path`. The fast-lane skip does not apply: this feature adds the `PaymentService` RPCs and the provider-notification HTTP route, so the contract changes.
