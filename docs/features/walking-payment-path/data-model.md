---
status: Draft
owner: "Ksym Owly"
reviewers: ["Tech Lead", "Security Lead"]
updated_at: "2026-11-22"
feature_size: "M"
---

# Data model — walking-payment-path

> **Sources:** [spec](spec.md) §5 / §6, [SAD](sad.md) §5 (table ownership), §6 (persist / read notes), §8 (Validation, Status transitions, ID strategy, Time), feature ADRs [0003](adr/0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment.md), [0004](adr/0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call.md), [0005](adr/0005-apply-final-outcomes-with-one-conditional-update-guarded-by-processing.md), [0006](adr/0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key.md), [0009](adr/0009-accept-the-currency-as-a-plain-string-validated-against-the-supported-set.md), [0010](adr/0010-provision-merchants-with-a-seed-fixture-not-a-migration.md); repo [ADR-0003](../../adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md).
> **Staged migrations:** [`migrations/`](migrations/) (01 merchants, 02 payments, 03 jobs). They are **not** in the live `migrations/` tree yet; `implement` promotes them.

The schema is greenfield: three tables, all new. The conventions come from the architecture, so none of them is new here. IDs are UUIDv7 generated in Go and stored as `uuid` with no DB default. Invariants are DB constraints (CHECK, UNIQUE, FK, NOT NULL). There are no triggers and no stored procedures. Timestamps are `timestamptz` computed by the database. Tables and columns are plural `snake_case`, and constraints are named explicitly `<table>_<column>_{pkey|fkey|key|check}` / `<table>_<purpose>_idx` so that `postgres.IsUniqueViolation` / `IsCheckViolation` callers and tests can match on a stable name.

## ER diagram

```mermaid
erDiagram
    merchants ||--o{ payments : owns
    payments ||--o| jobs : "has one charge job"
    merchants {
        uuid id PK
        text name
        timestamptz created_at
    }
    payments {
        uuid id PK
        uuid merchant_id FK
        bigint amount
        text currency
        text order_id
        text status
        text provider_reference
        timestamptz created_at
        timestamptz updated_at
    }
    jobs {
        uuid id PK
        text kind
        uuid payment_id FK
        text status
        integer attempts
        timestamptz next_attempt_at
        timestamptz created_at
        timestamptz updated_at
    }
```

`payments ||--o| jobs` shows this step's rule of one job of kind `charge` per payment. The constraint behind it is `UNIQUE (payment_id, kind)`, so step 7's `status_check` kind will turn the relationship into one-to-many without a schema change to the key. The "o" side reflects the database, not the domain. AC-15 makes the job mandatory, and the create transaction enforces it. No FK can point back from the payment, because the payment row is inserted first.

## Entities

### Aggregate: Merchant (root)

Owned by `internal/merchant` (read-only in this step). Rows come from the seed fixture, never from a migration (ADR-0010). Step 3 adds API-key columns.

#### `merchants`

| Column | Type | Constraints | Notes |
|---|---|---|---|
| `id` | uuid | PK (`merchants_pkey`), app-generated UUIDv7 | This is the value of the `x-payflow-merchant-id` metadata entry (ADR-0002). Seeded ids are fixed constants. |
| `name` | text | NOT NULL, CHECK `btrim(name) <> ''` | Display / log label only. Not validated by any AC. |
| `created_at` | timestamptz | NOT NULL DEFAULT `now()` | No `updated_at`: nothing updates a merchant in this step. Step 3 adds it if it adds updates. |

**Aggregate root:** root.
**Access patterns:** the interceptor's lookup by identifier on every RPC (Flow 4, Critical flow 1) → `merchants_pkey`.
**Constraints:** PK on `id`; CHECK `merchants_name_check`.

### Aggregate: Payment (root) → charge job

Owned by `internal/payment`, which inserts the payment and its charge job in one `postgres.WithTx` (AC-15). It is also the only writer of `payments.status` and `payments.provider_reference` (SAD §8, ADR-0005). `internal/worker` owns the queue mechanics on `jobs` (claim, reschedule, close). The job belongs to the payment aggregate because AC-15 is a payment rule (SAD §5).

#### `payments`

| Column | Type | Constraints | Notes |
|---|---|---|---|
| `id` | uuid | PK (`payments_pkey`), app-generated UUIDv7 | The payment id is the provider deduplication and correlation key (ADR-0006). |
| `merchant_id` | uuid | NOT NULL, FK → `merchants(id)` (`payments_merchant_id_fkey`) | Taken from the request context, never from the message (SAD §8). Indexed below. |
| `amount` | bigint | NOT NULL, CHECK `amount BETWEEN 1 AND 99999999999` | Whole minor units, Go `int64` (AC-02, ADR-0009). |
| `currency` | text | NOT NULL, CHECK `currency IN ('UAH','USD','EUR')` | Plain string, case-sensitive (AC-03, ADR-0009). A new currency = code + a migration that replaces this CHECK. |
| `order_id` | text | NOT NULL, CHECK `char_length(order_id) BETWEEN 1 AND 64 AND order_id ~ '[^[:space:]]'` | Stored exactly as sent (AC-04). `char_length` counts code points, the same as `utf8.RuneCountInString`. Verified: 64 Cyrillic characters (128 bytes) pass. The "not only whitespace" clause is a backstop. See the note below. |
| `status` | text | NOT NULL, CHECK `status IN ('processing','succeeded','declined','failed','unknown')` | The five statuses of the contract (spec §2). No DB default: the create INSERT states `'processing'`. The transition rule is the conditional UPDATE, not a constraint (ADR-0005). |
| `provider_reference` | text | NULL, CHECK `provider_reference IS NULL OR provider_reference <> ''` | The provider's opaque reference. It is written only by the "set if empty" update (`… WHERE id = $1 AND provider_reference IS NULL`). Zero rows means already set; a different value is logged as a conflict (AC-10, AC-14). |
| `created_at` | timestamptz | NOT NULL DEFAULT `now()` | |
| `updated_at` | timestamptz | NOT NULL DEFAULT `now()` | Set to `now()` explicitly by every UPDATE statement in `internal/payment` (no trigger, repo ADR-0003). |

**Aggregate root:** root.
**Access patterns:**
- Merchant read by id: `WHERE id = $1 AND merchant_id = $2` (Flow 4, AC-06/07/08) → `payments_pkey`. The merchant predicate is a filter on the single PK row, so a foreign payment and a missing one take the same path.
- Apply an outcome: `UPDATE … SET status = $2, updated_at = now() WHERE id = $1 AND status = 'processing'` (Critical flow 3, notification races, AC-09/12b/16) → `payments_pkey`.
- Zero-row follow-up read of status by id (AC-11 vs AC-12) → `payments_pkey`.
- Record acceptance: `UPDATE … SET provider_reference = $2, updated_at = now() WHERE id = $1 AND provider_reference IS NULL` (Critical flow 2, AC-10/14) → `payments_pkey`.
- Worker's unlocked status read for the AC-18 pre-check → `payments_pkey`.
**Constraints:** PK; FK → `merchants(id)`; CHECKs `payments_amount_check`, `payments_currency_check`, `payments_order_id_check`, `payments_status_check`, `payments_provider_reference_check`.

> **Order-id whitespace note.** Go validation (`unicode.IsSpace`) is authoritative and produces the AC-04 message. The DB clause uses POSIX `[[:space:]]`, whose set depends on the database's ctype locale. This was checked on the pinned `postgres:17.6-alpine` image by comparing every code point up to U+2FFFF. PostgreSQL's space set is a strict subset of Go's: it lacks U+00A0, U+1680, U+2007 and U+202F. So a string Go accepts always passes the CHECK, and the backstop can only be laxer than Go, never stricter. Re-check if the image or the database locale changes.

#### `jobs`

A charge request is a job of kind `charge` (glossary mapping, ADR-0003).

| Column | Type | Constraints | Notes |
|---|---|---|---|
| `id` | uuid | PK (`jobs_pkey`), app-generated UUIDv7 | `job_id` in logs (SAD §8). |
| `kind` | text | NOT NULL, CHECK `kind IN ('charge')` | Step 7 adds `'status_check'` by replacing the CHECK. |
| `payment_id` | uuid | NOT NULL, FK → `payments(id)` (`jobs_payment_id_fkey`) | Covered by the unique index below (leading column). |
| `status` | text | NOT NULL, CHECK `status IN ('pending','delivered','skipped','refused')` | `pending` = due or waiting for a retry. `delivered` = accepted (first time or a repeat). `skipped` = payment already final (AC-18). `refused` = 4xx from the provider (spec §3, R9). The last three are closed and are never reopened in this step. There is no dead-letter state (SAD §6 flags, R8). No DB default: the create INSERT states `'pending'`. |
| `attempts` | integer | NOT NULL DEFAULT 0, CHECK `attempts >= 0` | Incremented once per delivery attempt (all classes). It goes into every attempt log entry (§7). Step 8 caps it. |
| `next_attempt_at` | timestamptz | NOT NULL DEFAULT `now()` | Due immediately on create. A retryable attempt (or one that failed after the provider call) sets `clock_timestamp() + retry delay` in SQL: the delay counts from the end of the attempt, on the DB clock (SAD §8 Time). Not `now()`, which is the start of the claim transaction, opened before the provider call. |
| `created_at` | timestamptz | NOT NULL DEFAULT `now()` | |
| `updated_at` | timestamptz | NOT NULL DEFAULT `now()` | Set explicitly by every reschedule / close UPDATE in `internal/worker`. |

**Aggregate root:** Payment (inserted by `internal/payment` in the create transaction; queue mechanics in `internal/worker`).
**Access patterns:**
- Claim: `SELECT … FROM jobs WHERE kind = 'charge' AND status = 'pending' AND next_attempt_at <= now() ORDER BY next_attempt_at LIMIT 1 FOR UPDATE SKIP LOCKED` (ADR-0004, outage flow) → `jobs_due_idx`.
- Reschedule / close by id inside the claim transaction → `jobs_pkey`.
- Retry after a failed attempt (claim rolled back): one statement by id, only while `pending`, due and unlocked (`FOR UPDATE SKIP LOCKED`) → `jobs_pkey`.
- One charge job per payment on insert (AC-01, ADR-0003) → `jobs_payment_id_kind_key`.
**Constraints:** PK; FK → `payments(id)`; UNIQUE `jobs_payment_id_kind_key (payment_id, kind)`; CHECKs `jobs_kind_check`, `jobs_status_check`, `jobs_attempts_check`.

Lease columns (`locked_until`, …) are step 8's (ADR-0004) and are deliberately absent. There is no `last_error` column: the attempt class and reason live in the structured log (SAD §7).

### Deletes

No delete path exists in this step. Every FK uses the default `NO ACTION`, so a merchant with payments, or a payment with a job, cannot be deleted by accident. Nothing soft-deletes, and there is no `deleted_at`.

## Indexes

| Index | Columns | Query it serves |
|---|---|---|
| `merchants_pkey` | `merchants (id)` | Interceptor lookup of the merchant by identifier on every RPC (Flow 4 "reads merchants by identifier"; Critical flow 1 "look up the merchant") |
| `payments_pkey` | `payments (id)` | Merchant read `WHERE id = $1 AND merchant_id = $2` (Flow 4 "reads payments by id and merchant id"); conditional outcome UPDATE and its zero-row status read (Critical flow 3, notification races "reads payments by id"); set-if-empty provider reference; the worker's AC-18 status read |
| `payments_merchant_id_idx` | `payments (merchant_id)` | FK hygiene for `payments_merchant_id_fkey`: the RI check on a merchant delete/key change, which otherwise scans `payments`. No read in this step uses it. Steps 4/5 are expected to add a `(merchant_id, …)` unique index that makes this one redundant. Drop it then. |
| `jobs_pkey` | `jobs (id)` | Reschedule (`attempts + 1`, `next_attempt_at = clock_timestamp() + delay`) and close (`delivered` / `skipped` / `refused`) by job id inside the claim transaction (Critical flow 2, outage and repeated-delivery flows "persists job attempt count / closed") |
| `jobs_payment_id_kind_key` | `jobs (payment_id, kind)` UNIQUE | "One job per kind and payment" (ADR-0003, AC-01). It also serves as the index for `jobs_payment_id_fkey` |
| `jobs_due_idx` | `jobs (kind, next_attempt_at) WHERE status = 'pending'` | The worker's claim (outage flow "reads charge jobs by kind and next-attempt time", ADR-0004). The partial predicate keeps closed jobs out of the index, so polling every 200 ms stays a tiny range scan. Verified plan: `Limit → LockRows → Index Scan using jobs_due_idx` |

## Test fixtures

Fixtures stay out of `migrations/`. Two pieces, both PII-free (synthetic names, no e-mails or phones):

- **Seed fixture** — staged at [`seed/merchants.sql`](seed/merchants.sql), proposed home `internal/seed/merchants.sql` with a tiny `internal/seed` package exposing `seed.FS` (embed, mirroring `migrations.FS`, no build tag). It is applied by the compose one-shot `seed` job (after `migrate`, SAD §7) and by `internal/testutil`. It inserts two merchants with `ON CONFLICT (id) DO NOTHING` (idempotent, verified by running it twice):
  - `01900000-0000-7000-8000-00000000000a` — `Test Merchant A`
  - `01900000-0000-7000-8000-00000000000b` — `Test Merchant B`
- **Go helpers in `internal/testutil`** (integration build tag, written by `implement` per the repo's test-first rule):
  - `MerchantA`, `MerchantB` — `uuid.UUID` constants equal to the seed ids, so tests never hard-code strings.
  - `SeedMerchants(t, pool)` — applies `seed.FS`. `NewPostgres` calls it after `MigrateUp` so every integration test sees both merchants (ADR-0010).
  - `InsertPayment(t, pool, PaymentFixture{…})` — builder with defaults `merchant = MerchantA`, `amount = 1000`, `currency = "UAH"`, `order_id = "order-<uuidv7>"`, `status = "processing"`, no provider reference. Overrides set a final status or a provider reference directly for the AC-12 / AC-18 setups.
  - `InsertChargeJob(t, pool, paymentID, JobFixture{…})` — defaults `status = "pending"`, `attempts = 0`, `next_attempt_at = now()`. Used for the claim / AC-18 / reschedule integration tests without going through the create service.
