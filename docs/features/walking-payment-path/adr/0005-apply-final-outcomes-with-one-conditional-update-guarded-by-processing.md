---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0005 — Apply final outcomes with one conditional update guarded by `processing`

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

A payment leaves `processing` exactly once. Two provider notifications for the same payment, possibly with different outcomes, can arrive at the same time. The worker can be recording the provider's acceptance at that same moment. A notification can also arrive before the acceptance is recorded (spec AC-10, AC-12, AC-12b). Step 6 will add stale-event ordering, and step 7 will add status checks as a second source of final status under the same "first final result wins" rule. Repo ADR-0003 wants invariants held by PostgreSQL, not only by Go checks, and forbids stored procedures. A rule that compares old and new values cannot be a CHECK constraint.

## Decision drivers

- Top-3 quality goal 1, status integrity: 0 final-status regressions (spec §6 NFR); first final outcome recorded wins (glossary "Provider notification").
- Spec AC-10 / AC-14: recording the acceptance stores the provider reference and never changes the status; the reference is never replaced.
- Repo ADR-0003: invariants in PostgreSQL, no stored procedures (excludes a guard trigger, whose function is a stored procedure).

## Considered options

1. **One conditional update (compare-and-set)** — `UPDATE payments SET status = $final … WHERE id = $id AND status = 'processing' RETURNING …`; zero rows → one read to tell "unknown payment" from "already final" for the log. The acceptance is a separate conditional update of `provider_reference … WHERE provider_reference IS NULL` that never touches `status`.
2. **Lock, decide in Go, write** — `SELECT … FOR UPDATE`, check the transition against a Go state-machine table, `UPDATE`, commit.

## Decision outcome

**Chosen:** Option 1. PostgreSQL decides the race inside one statement, with no window between read and write. The rule lives in the database, as repo ADR-0003 asks. Step 6 extends the same predicate with an event-version condition (`docs/spikes.md`), and step 7 reuses it for status checks.

## Consequences

**Positive**
- Exactly one of any number of concurrent final outcomes is applied; the rest see zero rows and take the "already final" path (AC-12b).
- Recording the acceptance and applying an outcome touch different columns under different predicates. Neither can undo the other, in either order (AC-10).
- A different provider reference arriving later never overwrites the first; the zero-row result is logged as a conflict (AC-14).

**Negative**
- The rule lives in a SQL predicate, not in a constraint: an `UPDATE` written elsewhere without it would bypass the rule. Status changes must therefore go only through the payment repository's dedicated functions. Code review and an integration test on concurrent outcomes guard this.
- The "why was it ignored" distinction costs a second read, but only on the ignored path.

**Neutral**
- Allowed statuses are still a CHECK constraint; the transition rule is the predicate.
- If later steps need richer transitions (`unknown` → final in step 7), the predicate becomes `status IN ('processing', 'unknown')`.

## Links

- Spec: [[../spec.md]] AC-09, AC-10, AC-11, AC-12, AC-12b, AC-14, AC-16
- SAD: [[../sad.md]] §4, §6
- Related ADR: [[0006-use-the-payment-id-as-the-provider-deduplication-and-correlation-key]]; repo [ADR-0003](../../../adr/0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
