---
status: Accepted
owner: "project owner (architect)"
reviewers: []
updated_at: "2026-11-12"
feature_size: ""
ticket: ""
---

# 0003 — Guard invariants with PostgreSQL constraints and orchestrate in Go with pgx and hand-written SQL

- **Status:** Accepted
- **Date:** 2026-11-12
- **Deciders:** project owner, during the greenfield survey

## Context

PayFlow's guarantees live in SQL: a conditional `UPDATE ... WHERE status IN (...) AND version < $n`, `FOR UPDATE SKIP LOCKED`, partial unique indexes, a payment-plus-job transaction. How Go talks to the database decides whether those statements are visible and defensible in an interview. Stored procedures were discussed explicitly and rejected.

## Decision drivers

- Invariants such as "one payment per idempotency key" must hold even when two requests race (`docs/spikes.md` S3, S4).
- An interviewer must be able to see each critical statement directly (`docs/idea-brief.md` §3).
- Minimise tooling that can stall progress (`docs/idea-brief.md` §6).

## Considered options

1. **pgx v5 + hand-written SQL** — queries as strings in each domain's repository.
2. **sqlc** — SQL files compiled into typed Go functions.
3. **ORM (GORM)** — SQL built by the library.
4. **Stored procedures** — state transitions as PL/pgSQL functions.

## Decision outcome

**Chosen:** Option 1, with the database guarding invariants through constraints (CHECK on status, unique and partial unique indexes, FK, NOT NULL) and Go orchestrating the flow. Every critical transition is already a single atomic SQL statement, so a stored procedure adds no atomicity while splitting logic across two languages; sqlc adds a code-generation step; an ORM hides the very statements the project exists to show.

IDs are UUIDv7 generated in Go: not guessable, insert-ordered for the B-tree index, and known before the INSERT. Migrations use goose with timestamped versions so parallel branches never collide on a number.

## Consequences

**Positive**
- Race conditions are stopped by the database, not by check-then-insert code.
- Each critical statement is readable in one place.

**Negative**
- Column-name typos are caught by integration tests, not the compiler.
- Row scanning is written by hand (eased by `pgx.CollectRows`).

**Neutral**
- Moving to sqlc later is mechanical: the SQL stays the same.

## Links

- Spikes: [`../spikes.md`](../spikes.md) Decisions from the interview
- Map: [`../architecture-map.md`](../architecture-map.md) §Conventions
- Related ADR: [0001](./0001-build-on-go-and-postgresql.md)
