---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead", "Security Lead"]
updated_at: "2026-11-22"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0010 — Provision merchants with a seed fixture, not a migration

- **Status:** Accepted
- **Date:** 2026-11-22
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

In this step every request names a merchant, and that merchant must be one of at least two pre-provisioned merchants, so that isolation can be tested (spec §3). Spec OQ-2 asks how those merchants come into existence; the spec's default is a development/test fixture, not part of the shipped schema change, so that step 3 has nothing to undo. Since end-to-end tests run against the docker compose stack ([ADR-0008](0008-run-end-to-end-tests-against-the-docker-compose-stack.md)), the merchants must be present in the compose database before any scenario starts, and in every Testcontainers database used by integration tests.

## Decision drivers

- Spec §3 / AC-05 / AC-06: at least two recognised merchants exist; an unknown identifier is refused.
- Spec OQ-2 default and spec §7 reopen-count KPI: step 3 replaces how a merchant proves its identity without undoing this step's schema.
- ADR-0008: the compose stack is the end-to-end topology; repo convention: `internal/testutil` applies migrations for every integration test.

## Considered options

1. **Seed fixture** — the `merchants` table is created by a goose migration; its rows come from a seed SQL file with two merchants, applied by a one-shot `seed` service in `docker-compose.yml` after `migrate`, and by `internal/testutil` for integration tests.
2. **Rows inserted by a migration** — the migration that creates `merchants` also inserts the two merchants, so every environment has them automatically.
3. **Decide at the data-model stage** — keep OQ-2 open and let `data-model` choose.

## Decision outcome

**Chosen:** Option 1. Demo, end-to-end and integration tests all see the same merchants, while the shipped schema stays free of fixture data. Step 3 adds API keys by changing the seed, not by writing a down-migration for rows. Option 2 bakes test merchants into every database for good. Option 3 would leave the compose harness of ADR-0008 unable to start until a later stage changes compose anyway.

## Consequences

**Positive**
- One source of test merchants for every environment; their ids are known constants the tests can use.
- The migration history contains only schema; step 3's change is local to the seed and `internal/merchant`.

**Negative**
- One more compose service and one more file to keep in step with the `merchants` schema; a schema change without a seed update breaks the stack at start-up (loudly, which is acceptable).
- A fresh database created outside compose and `testutil` has no merchants until the seed is applied by hand.

**Neutral**
- The exact file location, merchant ids and seed mechanism (plain `psql` in a one-shot container, or a small Go command) are settled by the `data-model` and `tasks` stages.

## Links

- Spec: [[../spec.md]] §3, §8 OQ-2, AC-05, AC-06
- SAD: [[../sad.md]] §11
- Related ADR: [[0002-carry-merchant-identity-in-grpc-metadata-resolved-by-an-interceptor]], [[0008-run-end-to-end-tests-against-the-docker-compose-stack]]
