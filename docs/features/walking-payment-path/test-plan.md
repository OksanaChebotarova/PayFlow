---
status: Draft
owner: "Ksym Owly"
reviewers: ["Ksym Owly (implementing engineer)", "Tech Lead"]
updated_at: "2026-11-23"
feature_size: "M"
---

# Test plan — walking-payment-path

> **Sources:** [spec](spec.md) §5 (AC-01…AC-18, 21 criteria) and §6 (NFRs), [SAD](sad.md) §6 (flows and the AC coverage table) and §10 (QG-1…QG-5), [data-model](data-model.md) (tables and test fixtures), [contracts](contracts/) (merchant API, provider charge API, notification events).

A merchant creates a payment, the worker delivers its charge request to the provider, and the provider's notification moves it to a final status. Along the way three rules hold: an outage never loses a payment, an irrelevant notification never changes one, and a repeated charge request never charges twice.

## Levels

| Level | Scope | Strategy (generic — no tool names) |
|---|---|---|
| Unit | Pure rules with no I/O: payment-input validation (amount, currency, order id, all-violations reporting), notification parsing (payment id, outcome), the provider-attempt classification rule (accepted / retryable / refused). | In-memory and table-driven, next to the code. No database, no network. |
| Integration | One module against the real dependency it owns: the payment service and repository, the merchant API transport, the notification intake, the worker loop and its job-queue statements, the mock provider's charge endpoint. | An ephemeral real database in a throwaway container, migrated and seeded per suite. The external provider is replaced by a local in-process test HTTP server in worker tests. That stands in for another participant, not for the datastore. |
| Contract | The three agreed boundaries: the merchant API (create / read responses and the error details shape), the provider charge API (PayFlow's client and the mock provider both match it), and the provider notification event (the mock's notifier emits it, the intake accepts it). | The real payloads produced by each side are validated against the committed contract files (`contracts/openapi.yaml`, `contracts/provider.openapi.yaml`, `contracts/events.md`, the merchant API definition). No hand-rolled stubs of the shape. |
| E2E | One full flow per critical user story through the real entry points: the merchant API, the worker, the real mock provider and its control routes, on the local stack. | The local stack is started fresh. Tests begin only after every part reports ready (spec OQ-3). The mock provider's behaviour mode is switched through its control routes. |
| Load | The two numeric latency NFRs (create p95, read p95). | The load tool already in your repo, or e.g. k6 or Locust. A sequential loop inside the test suite is enough for these numbers. |

<!-- N/A: Component / Visual-regression / E2E-through-UI — sad.md target_surfaces is [backend-service, worker]; no UI surface. -->

## AC coverage

| AC (spec.md §5) | Test name (intent-based) | Level | Expected outcome |
|---|---|---|---|
| AC-01 happy path | `valid create records a processing payment with exactly one pending charge request` | integration | One payment in processing, owned by the calling merchant; exactly one pending charge request for it, due now; the id and status come back at once. |
| AC-01 happy path | `create response matches the merchant API contract` | contract | The create answer carries the payment id and the processing status in the agreed shape. |
| AC-01 happy path | `walking path: created payment reaches succeeded` | e2e | Create answers processing; a later read shows succeeded (timing asserted under AC-09). |
| AC-02 error | `amount outside 1..99 999 999 999 minor units is rejected` | unit | Zero, negative, and 100 000 000 000 are rejected with the amount rule; 1 and 99 999 999 999 pass. |
| AC-02 error | `create with an invalid amount stores nothing and names the amount rule` | integration | No payment and no charge request exist afterwards; the merchant is told the amount must be a whole number of minor units from 1 to 99 999 999 999. |
| AC-03 error | `currency outside exactly UAH, USD, EUR is rejected` | unit | "uah", "GBP" and empty are rejected; the answer names the three supported currencies; upper-case UAH, USD and EUR pass. |
| AC-03 error | `create with an unsupported currency stores nothing and names the supported set` | integration | No rows created; the merchant is told which currencies are supported. |
| AC-04 error | `order id that is empty, whitespace-only or over 64 characters is rejected` | unit | Empty, spaces-only and 65-character ids are rejected; 64 Cyrillic characters (128 bytes) pass, because length counts characters, not bytes. |
| AC-04 error | `accepted order id is stored exactly as sent` | integration | An order id with leading and trailing spaces and 64 multi-byte characters reads back unchanged; an invalid one stores nothing and the merchant is told the order id is required and at most 64 characters. |
| AC-04b error | `every invalid field is reported, not only the first` | unit | Validation of an input with a bad amount, currency and order id returns all three violations. |
| AC-04b error | `create with several invalid fields answers once with all of them` | integration | One refusal lists every invalid field; nothing is created. |
| AC-04b error | `field-violation answer matches the merchant API contract` | contract | The refusal carries one violation entry per invalid field in the agreed error-details shape and reason. |
| AC-05 authorization | `create without a merchant identifier or with an unknown one is refused and records nothing` | integration | Missing, unknown and malformed identifiers are all refused as an unrecognised merchant; the payment and charge-request row counts are unchanged. |
| AC-05 authorization | `read without a recognised merchant reveals nothing` | integration | The read is refused as an unrecognised merchant, even for an id of an existing payment; no payment data is in the answer. |
| AC-06 authorization | `another merchant's payment is indistinguishable from a missing one` | integration | Merchant A's read of merchant B's payment, of a well-formed unknown id and of a malformed id give identical serialized answers (same outcome, same reason, same message). |
| AC-07 happy path | `merchant reads its own payment's status, amount, currency and order id` | integration | Right after create the read shows processing with the values sent; after a final outcome is applied it shows that final status. |
| AC-07 happy path | `merchant polls its payment from processing to succeeded` | e2e | Reads show processing, then succeeded; amount, currency and order id never change. |
| AC-08 error | `malformed or unknown payment id is reported as no such payment` | integration | Both reads tell the merchant no such payment exists. |
| AC-09 cross-context | `success notification makes a processing payment succeeded and is acknowledged after the write` | integration | The payment becomes succeeded; the intake acknowledges only after the status is committed (a reader that sees the acknowledgement always sees succeeded). |
| AC-09 cross-context | `mock provider's notification is accepted by the notification intake` | contract | The notification the real mock emits validates against the agreed event shape and is accepted by the intake's parser. |
| AC-09 cross-context | `created payment is succeeded within 5 s of the create acknowledgement` | e2e | With the mock in its default mode, the first read showing succeeded comes ≤ 5 s after the create acknowledgement, on every run. |
| AC-09b error | `notification whose effect cannot be recorded is not acknowledged` | integration | With the database made unavailable to the intake, the notification is not acknowledged and the payment is unchanged. |
| AC-09b error | `redelivered notification after recovery is handled like the first delivery` | integration | Once the database is back, the same notification makes a processing payment final (AC-09 / AC-16 path) or is ignored as already final (AC-12 path). |
| AC-10 cross-context | `success notification before the recorded acceptance still wins` | integration | The notification makes the payment succeeded with no provider reference; recording the acceptance afterwards stores the reference and leaves the status succeeded. |
| AC-10 cross-context | `notification never sets the provider reference` | integration | After any notification the provider reference is still empty until an acceptance is recorded. |
| AC-11 cross-context | `notification for an unknown payment is acknowledged and changes nothing` | integration | Acknowledged; no payment row changes; one structured log entry says a notification for an unknown payment was ignored and carries the named payment id. |
| AC-11 cross-context | `unknown-payment notification on the running stack is ignored` | e2e | The intake acknowledges it; the merchant's existing payments are unchanged. |
| AC-12 domain invariant | `notification for a final payment keeps the final status` | integration | For each final status, a repeat with the same and with a different outcome is acknowledged, the row stays byte-identical, and one structured log entry says it was ignored because the payment is already final, with the payment id. |
| AC-12 domain invariant | `repeat notification after succeeded does not change what the merchant reads` | e2e | After succeeded, a declined notification for the same payment is acknowledged and the merchant still reads succeeded. |
| AC-12b domain invariant | `concurrent final outcomes apply exactly one, the first recorded` | integration | Many concurrent callers apply different final outcomes to one processing payment; exactly one reports a changed row, the stored status equals that one, and every other caller takes the already-final path with its log entry. |
| AC-12b domain invariant | `notification during acceptance recording leaves exactly one final status` | integration | A notification and an acceptance recorded at the same time end with the notification's status and the provider reference stored; recording the acceptance never changes the status. |
| AC-13 cross-context | `connection failure, provider internal failure and no reply in time are retryable` | integration | Each of the three attempt results leaves the charge request pending, increments its attempt count and schedules the next attempt 2 s later; the payment stays processing. |
| AC-13 cross-context | `retry re-delivers the same charge request, never a new one` | integration | Every delivery attempt for the payment carries the same payment id; there is still exactly one charge request for the payment. |
| AC-13 cross-context | `payment survives a provider outage in drop mode` | e2e | With the mock dropping connections for ≥ 3 retry intervals, the payment reads processing throughout and never as a failure; after switching back to default mode it reaches succeeded. |
| AC-13 cross-context | `payment survives a provider outage in unavailable mode` | e2e | Same as above with the mock reporting its own internal failure. |
| AC-13 cross-context | `payment survives a provider outage in hang mode` | e2e | Same as above with the mock never replying in time. |
| AC-14 domain invariant | `repeated charge for the same payment id returns the original acceptance and charges once` | integration | The mock provider answers a repeat with the original acceptance and provider reference; its charge count for that payment is 1. |
| AC-14 domain invariant | `a repeat acceptance is ordinary and a different reference never replaces the first` | integration | A repeat acceptance with the same reference closes the charge request as delivered; one with a different reference leaves the first reference stored and writes a conflict log entry. |
| AC-14 domain invariant | `charge request and acceptance match the provider charge contract` | contract | PayFlow's charge request and the mock provider's acceptance (first and repeat) both validate against the agreed provider charge API. |
| AC-14 domain invariant | `charge request delivered again after a lost acceptance charges once` | e2e | After the worker is made to deliver again following an acceptance, the mock's charge count is 1, the same provider reference came back both times and is stored once, and the payment reaches succeeded. |
| AC-15 domain invariant | `payment is not created when its charge request cannot be recorded` | integration | With the throwaway database made to refuse the charge-request insert, no payment row exists afterwards and the merchant is told to try again. |
| AC-16 cross-context | `declined and failed outcomes are parsed as final outcomes` | unit | The parser maps declined and failed to the matching final statuses. |
| AC-16 cross-context | `declined or failed notification makes a processing payment final` | integration | Acknowledged; the payment takes that status; the merchant's next read shows it. |
| AC-16 cross-context | `merchant reads declined and failed outcomes` | e2e | With the mock silent, the test delivers a declined notification for one payment and a failed one for another; the merchant reads each final status. |
| AC-17 cross-context | `notification with no, malformed or unknown fields is classified as malformed` | unit | Missing payment id, a non-well-formed payment id and an outcome outside succeeded / declined / failed are each classified as malformed. |
| AC-17 cross-context | `malformed notification is acknowledged, changes nothing and is logged` | integration | Acknowledged; no payment changes; one structured log entry says a malformed notification was ignored. |
| AC-17 cross-context | `malformed notification on the running stack is ignored` | e2e | The intake acknowledges it; the related payment stays processing until a well-formed outcome arrives. |
| AC-18 domain invariant | `due charge request of a final payment is closed without delivery` | integration | For a final payment with a pending charge request (first delivery or waiting for a retry), the worker closes the request as skipped, the provider receives no attempt, the payment keeps its final status, and one structured log entry says why. |

## Edge cases / error paths

Each error and authorization AC (AC-02, AC-03, AC-04, AC-04b, AC-05, AC-06, AC-08, AC-09b) has its own rows above. Additional boundary and failure cases the spec implies:

- Amount exactly 1 and exactly 99 999 999 999 → expected: accepted.
- Currency in mixed case ("Usd") → expected: rejected; the supported set is named.
- Order id of exactly 64 characters, including multi-byte ones → expected: accepted and stored as sent.
- Order id made only of Unicode whitespace that the database check does not treat as space (e.g. a no-break space) → expected: rejected by validation before reaching the database.
- Merchant identifier that is well formed but belongs to no merchant → expected: refused as an unrecognised merchant; nothing recorded.
- Payment id that is well formed but of a different version → expected: no such payment.
- Notification for a payment whose charge request has not been claimed yet → expected: the payment becomes final, and the later due charge request is closed without delivery (AC-18).
- Provider refuses the charge request as invalid → expected: the charge request is closed as refused, not retried; the payment stays processing (spec §3, step 7 decides). Order id uses the `keep-processing-` prefix in e2e.
- Database unavailable to the worker during a claim → expected: no charge request is lost; it is claimed again once the database is back.
- Provider back after the outage but the success notification is lost while PayFlow is down → expected: the payment stays processing (accepted debt until step 7). Not asserted in e2e; e2e starts only after every part reports ready.

## Test data

- **Seed strategy:** the shared merchant seed fixture (two merchants, A and B, fixed ids) is applied after migrations for every integration suite and by the local stack's seed job. Payments and charge requests are built with the fixture builders described in [data-model.md](data-model.md#test-fixtures): a payment builder with defaults (merchant A, amount 1000, UAH, a unique order id, processing, no provider reference) and overrides for final statuses or a stored reference; a charge-request builder with defaults (pending, zero attempts, due now). Tests refer to merchants through named constants, never literal ids.
- **Integration dependency:** an ephemeral real database in a throwaway container, migrated with the real migration files. No mocked store. AC-09b and AC-15 make that real database fail on purpose (unavailable connection; a test-only refusal of the charge-request insert installed in the throwaway database), never a fake repository.
- **Cleanup boundary:** per suite for the database container (created once per package, torn down at the end). Per test, every test creates its own payments with unique ids and order ids and asserts only on rows it created, so tests stay independent without truncation. Tests that count rows (AC-05, AC-15) compare before / after counts scoped to their own merchant or order-id prefix.
- **E2E data:** the local stack starts from an empty, migrated, seeded database per run. Every e2e payment uses a unique order id. A scenario that deliberately leaves a payment processing uses the order-id prefix `keep-processing-`. At the end of the run the suite counts the payments it created that are still processing, excluding that prefix; the count must be 0 (spec §7 KPI). The mock provider is switched back to its default mode after each scenario that changed it.

## NFR validation (load)

- **Create acknowledged, p95 ≤ 200 ms** → scenario: on the local stack, one merchant sends 100 valid creates sequentially (one request in flight, no think time; the run takes at most about 20 s). Assert the client-side p95 of the create acknowledgement ≤ 200 ms.
- **Read by id, p95 ≤ 100 ms** → scenario: the same run follows with 100 sequential reads of the payments just created (one in flight; about 10 s at most). Assert the client-side p95 of the read ≤ 100 ms.

Timing NFRs checked by e2e assertions, not load scenarios:

- **Charge request first delivery attempt ≤ 1 s after the create acknowledgement** → the mock's recorded arrival time of the first attempt minus the test's create-acknowledgement time ≤ 1 s (walking-path e2e).
- **Mock success notification sent ≤ 1 s after acceptance** → the mock's recorded send time minus its acceptance time ≤ 1 s (walking-path e2e).
- **Create → succeeded ≤ 5 s on every run** → AC-09 e2e row.
- **Fixed 2 s retry delay, no attempt cap** → in each AC-13 e2e scenario, the mock's attempt list shows ≥ 3 failed attempts, and each attempt starts 2.0 s to 3.0 s after the previous attempt ended (2 s delay + 200 ms worker poll + margin). The lower bound catches a missing delay; the upper bound catches a doubled one.
- **Charges per payment at the provider ≤ 1** → AC-14 integration and e2e rows.
- **Final-status regressions = 0** → AC-10, AC-12, AC-12b, AC-18 integration rows.

## CI placement

- **On every PR:** unit and contract (fast, no containers); integration (throwaway database container, already part of the repo's integration target).
- **On every PR to `main`, as a separate job:** e2e on the local stack. The spec's KPI asks for 20 of 20 consecutive green runs within 2 weeks of merge, so it must run often, not only before release.
- **On schedule / pre-release:** the latency scenario (create / read p95), because shared CI runners make latency numbers noisy. Run it on the local stack before shipping a step that touches the create or read path.
