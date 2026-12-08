---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0001 — Keep the mock provider outside PayFlow, behind the provider HTTP contract

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

The Provider is played by the mock provider (`cmd/mockprovider`, `internal/mockprovider`), whose code lives in this repository next to PayFlow's. That makes it tempting to let the two share Go types or the PostgreSQL database, for example to persist the mock's "already charged" state across restarts. This step fixes the charge-once rule (spec AC-14) and the notification rules (AC-09 … AC-17) against the mock. Roadmap step 7 then turns it into an "honest" mock with declines, timeouts and status checks. Whatever the mock can see, the tests stop proving about a real provider.

## Decision drivers

- Top-3 quality goal 2, charge-once under retries: the deduplication must be proven across a real network boundary, keyed only by what a real provider would receive (the payment id) — spec AC-14, NFR "charges per payment at provider: at most 1".
- Spec §1: the mock's behaviour is part of this step's contract (default mode, silent mode, repeated-request answer).
- Repo ADR-0002: binaries talk to each other only through PostgreSQL and HTTP — sharing the database would make the mock a PayFlow binary, not a provider.

## Considered options

1. **Outside the trust boundary, HTTP contract only** — the mock is a separate system: it receives charge requests and sends provider notifications over HTTP, keeps its own state in memory, never imports PayFlow's domain packages and never touches PayFlow's database.
2. **Inside PayFlow** — the mock is one more PayFlow container: it may share Go types with `internal/payment` and keep its state in PayFlow's PostgreSQL, so that state survives a mock restart.

## Decision outcome

**Chosen:** Option 1. Only the HTTP contract proves that a charge request keyed by the payment id is enough for a provider to deduplicate. Swapping the mock for a real provider later then touches only `internal/provider`, the HTTP client.

## Consequences

**Positive**
- The end-to-end tests exercise the same wire contract a real provider would see; nothing about PayFlow's internal state can leak into the mock's decisions.
- Replacing the mock with a real provider is local to `internal/provider` (plus configuration).
- Step 7's honest mock grows inside `internal/mockprovider` without touching PayFlow packages.

**Negative**
- The mock's state (charges per payment id, provider references, counts) lives in process memory and is lost when the mock restarts. A test of AC-14 must not restart the mock mid-scenario, and outages are simulated by switching the mock's behaviour rather than by killing the process when the test needs that state.
- Small duplication: the mock has its own request/response types for the provider contract instead of reusing PayFlow's.

**Neutral**
- Persisting the mock's state later (e.g. a file or its own database) remains possible without changing PayFlow.

## Links

- Spec: [[../spec.md]] §1 (mock provider behaviour), AC-14
- SAD: [[../sad.md]] §3
- Related ADR: repo [ADR-0002](../../../adr/0002-organize-code-by-domain-with-three-binaries.md)
