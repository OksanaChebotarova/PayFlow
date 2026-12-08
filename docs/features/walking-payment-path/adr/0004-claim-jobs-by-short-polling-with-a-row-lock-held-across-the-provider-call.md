---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0004 — Claim jobs by short polling, with a row lock held across the provider call

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

The worker must notice a new charge request quickly and deliver it to the provider. On failure it retries the same charge request after a fixed delay, with no attempt cap. Crash-safe processing, the lease and capped back-off belong to roadmap step 8 (spec §3). Step 8's own planning already notes that holding a row lock during the provider call is the simpler mechanism and a lease is the target. The claim must also not block provider notifications. A notification that arrives while the provider call is in flight must still be applied (spec AC-10).

## Decision drivers

- Top-3 quality goal 3, timeliness: first delivery attempt ≤ 1 s after create acknowledgement; create → succeeded ≤ 5 s (spec §6 NFR).
- Spec §6 NFR: fixed 2 s delay between deliveries of the same charge request, no cap.
- Top-3 quality goal 2, charge-once: a delivery repeated after any failure, including a worker crash, must be harmless (spec AC-14).
- Spec §3: crash-safe processing is step 8's invariant; this step must not pull it in.

## Considered options

1. **Short polling + row lock across the call** — every poll interval (default 200 ms) the worker opens a transaction, claims one due job with `SELECT … FOR UPDATE SKIP LOCKED LIMIT 1`, calls the provider, records the result (acceptance, reschedule +2 s, or close) and commits.
2. **`LISTEN/NOTIFY` wake-up + slow fallback poll** — the api signals new work on commit; the worker listens on a dedicated connection and still polls about once a second because a notify can be missed.
3. **Lease now** — claim sets `locked_until` and commits; the provider call happens outside any transaction; a separate update records the result.

## Decision outcome

**Chosen:** Option 1. It is the smallest mechanism that meets the 1 s first-attempt target. A crash simply rolls the claim back, so the job becomes due again and the provider deduplicates the repeat. It leaves step 8 its own invariant. Option 2 adds a second wake-up path to test without changing any NFR outcome. Option 3 is step 8's scope.

## Consequences

**Positive**
- Simple: one query shape, one transaction per attempt; `SKIP LOCKED` already lets several workers share the table. (Amended 2026-11-26, review N10: an attempt that fails after the provider call is rolled back and then rescheduled by one extra statement, which also uses `SKIP LOCKED` and touches the job only while it is still pending and due. The decision is unchanged.)
- A worker crash mid-call rolls back the claim; the job is retried and the provider answers the repeat with the original acceptance (AC-14).
- Only the job row is locked. The payment row is read without a lock, so a notification arriving during the call proceeds at once (AC-10).

**Negative**
- One pool connection and one open transaction are held for the duration of each provider call, bounded by the provider client timeout. Many workers facing a slow provider can exhaust the pool; this is the debt step 8's lease repays (§11).
- Polling issues about five small indexed queries per second when idle.

**Neutral**
- The poll interval, retry delay and provider timeout are configuration (`PAYFLOW_WORKER_POLL_INTERVAL`, `PAYFLOW_WORKER_RETRY_DELAY`, `PAYFLOW_PROVIDER_TIMEOUT` — SAD §7), not code.
- Step 8 replaces the claim with a lease without changing job rows' meaning or the provider contract.

## Links

- Spec: [[../spec.md]] §3 (crash-safe processing → step 8), §6 NFR, AC-10, AC-13, AC-14, AC-18
- SAD: [[../sad.md]] §4, §6
- Related ADR: [[0003-queue-charge-requests-in-a-generic-jobs-table-unique-per-kind-and-payment]]; `docs/spikes.md` S7 note (lease ADR due in step 8)
