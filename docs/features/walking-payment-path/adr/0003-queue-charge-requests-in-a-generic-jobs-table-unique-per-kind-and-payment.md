---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0003 — Queue charge requests in a generic jobs table, unique per kind and payment

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

Creating a payment must also record its pending charge request, atomically: a payment never exists without its charge request (spec AC-15). The api binary writes it and the worker binary picks it up. Repo ADR-0002 says the two binaries communicate only through PostgreSQL. Later steps add more background work for the same payment: step 7 adds status checks, step 8 adds a lease and capped back-off for every kind of work. The storage shape is shared by both binaries and by those later steps, and moving data to another shape later needs a migration.

## Decision drivers

- Top-3 quality goal 2, charge-once: a payment has exactly one charge request (glossary), held as a DB constraint, not only a Go check (repo ADR-0003).
- Top-3 quality goal 3, timeliness: the worker must find due work cheaply (first delivery attempt ≤ 1 s after create acknowledgement — spec §6 NFR).
- Repo conventions: the architecture map names a jobs table, and logs carry `job_id`.
- Steps 7 and 8 extend background work; one claim loop and one lease mechanism are cheaper to extend than two.

## Considered options

1. **Generic `jobs` table** — one row per unit of background work: `kind` (CHECK; only `charge` in this step), a typed `payment_id` FK column, status, attempt count, next-attempt time; `UNIQUE (kind, payment_id)` makes "one charge request per payment" a constraint.
2. **Dedicated `charge_requests` table** — keyed 1:1 by `payment_id`, so the primary key itself holds the one-per-payment rule; step 7 would add a second table for status checks.

## Decision outcome

**Chosen:** Option 1. It keeps the invariant in a constraint, matches the map and the logging convention, and gives steps 7 and 8 one table, one claim query and one lease to extend instead of two.

## Consequences

**Positive**
- "Exactly one charge request per payment" is enforced by `UNIQUE (kind, payment_id)`, and the payment row and its job row are inserted in one `postgres.WithTx` transaction.
- Step 7 adds a `kind` value; step 8 adds lease columns once, for every kind.
- A charge request is addressable by its own `job_id` for logs, separate from the `payment_id`.

**Negative**
- Columns that only one kind needs must be nullable or kept generic; kind-specific rules move into CHECK constraints keyed by `kind`.
- The glossary term "charge request" maps to "a job of kind `charge`": code and SQL must name that mapping explicitly so the domain term is not lost.

**Neutral**
- Background work not tied to a payment would not fit (`payment_id` is NOT NULL); none is planned in roadmap steps 3–8.
- Exact columns, indexes and status values are decided by the `data-model` stage within this shape.

## Links

- Spec: [[../spec.md]] AC-01, AC-13, AC-15, AC-18
- SAD: [[../sad.md]] §4
- Related ADR: [[0004-claim-jobs-by-short-polling-with-a-row-lock-held-across-the-provider-call]]; repo [ADR-0003](../../../adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
