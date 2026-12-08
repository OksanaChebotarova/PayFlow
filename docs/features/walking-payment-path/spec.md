---
status: Draft
owner: "Ksym Owly"
reviewers: ["Tech Lead", "Security Lead"]
updated_at: "2026-11-17"
feature_size: "M"
---

# Spec — walking-payment-path

> **Glossary:** [CONTEXT](../../../CONTEXT.md) (project-wide; no feature-level CONTEXT.md)
> **Reference module / docs / channels used:** `docs/idea-brief.md`, `docs/spikes.md` (S1), `docs/roadmap.md` (step 2), `docs/architecture-map.md`, plus the interview.

## 1. Context

Roadmap steps 3–8 each add one invariant (merchant isolation, idempotent creation, duplicate-order guard, hardened notifications, unknown outcomes, a crash-safe worker) to a payment that must already travel from a merchant's request to a final status. Today the repository is a scaffold: the three binaries boot, but a merchant cannot create a payment and nothing ever reaches the provider. The merchant needs to create a payment and learn its outcome. The owner needs a thin, always-runnable path to hang each next invariant on. The interviewer needs a green check proving the path exists.

Why now: step 1 (repo skeleton) is done, and steps 3 and 6 are blocked until this path exists. There is no external deadline. The driver is the owner's job-search momentum, and the owner's stated risks are getting stuck on the hardest part and rewriting toward an ideal.

The committed approach is "happy path, settled rules". The step proves create → succeeded end to end. It also proves the three rules this step decides, each with its own check, so later steps build on them without reopening this one:

- a provider outage leaves the payment processing until it is charged later;
- a provider notification for an unknown or already-final payment changes nothing;
- a charge request delivered to the provider more than once never takes money twice, because the payment id is its deduplication key.

A thinner variant was rejected because it ships those rules untested. The multi-perspective review scored it neutral on every lens, because it collides with the "a green step is never reopened" rule. An outage-demo variant was rejected because it pulls in the scope of steps 6, 8 and 10 and is L-sized. It scored negative on the engineer and executive lenses.

Competitive research shows Stripe, Adyen and Hyperswitch all treat the provider's asynchronous notification as the source of truth, with polling as a fallback. None of them documents what to do with a notification for an unknown or already-final payment, so this spec states it. RICE scored 4.8 (Reach 3 × Impact 3 × Confidence 0.8 ÷ Effort 1.5). Feasibility is ☑ for tech, skills and time.

The sharpest failure vector from the adversarial review is a notification arriving before PayFlow has recorded the provider's acceptance. That is closed by having the provider identify payments by PayFlow's own payment id.

The mock provider's behaviour is part of this step's contract. By default it accepts a charge request and sends a success notification for it within 1 s. Tests can switch it to accept and stay silent, and then deliver the notification themselves (AC-10, AC-12, AC-16, AC-17). A repeated charge request for the same payment id gets back the original acceptance and provider reference.

Traceability: `docs/idea-brief.md` §7 Recommendation; `docs/spikes.md` S1 (walking skeleton) and its decisions table; `docs/roadmap.md` step 2.

## 2. Goals

- A payment travels from creation to a final status through every part of the system with no manual step, proven by an automated end-to-end check.
- The three rules this step owns each have their own check, so the step closes for good. The rules are: an outage never loses a payment; an irrelevant notification never changes one; a repeated charge request never charges twice.
- Later steps may add inputs and replace the mechanisms listed in §3, but they never change what this step established: the existing input fields and their validation rules, the five payment statuses, the shape of a payment read, merchant scoping and the three rules above. All five statuses are part of the contract from this step, unknown included, even though only step 7 produces unknown. A later step may add fields to a payment read, but it never removes or renames an existing field or changes what it means.

## 3. Non-goals

- **Real merchant authentication.** Step 3 owns it. Here, every request carries a merchant identifier, which is checked against the pre-provisioned merchants. There are at least two of them, so isolation between merchants is tested in this step. Nothing proves that the caller owns the identifier. Step 3 only replaces how a merchant proves its identity.
- **Idempotent creation and the duplicate-order guard.** Steps 4 and 5 own them, and each has its own invariant and test.
- **Notification hardening.** Step 6 owns authenticity checks, event deduplication, stale-event ordering, refusing malformed notifications and any stored record of received notifications. Here, an ignored notification leaves only a structured log entry. Until then an unsigned notification can mark a payment succeeded. That is accepted debt, tolerable only while the stack runs locally.
- **A provider that produces declined, failed or timed-out outcomes.** Step 7 owns these provider scenarios, along with timeout → unknown, status checks and recovering a notification that was lost while PayFlow was unavailable. PayFlow already applies any final outcome it is notified of (AC-16). A payment whose notification was lost stays processing until step 7. So does a payment whose charge request the provider refuses as invalid: that refusal is logged, not retried, and step 7 decides its outcome.
- **Crash-safe charge processing.** Step 8 owns it, along with capped back-off. Retries here use a fixed delay with no attempt cap.
- **Listing or searching payments.** It adds breadth rather than depth, and the idea brief names breadth as scope creep.

## 4. User stories

### US-01: Create a payment

**As a** Merchant
**I want** to ask PayFlow to collect an amount in a supported currency for one of my orders
**So that** I get a payment id and know the charge is under way without waiting for the provider

### US-02: Read a payment's status

**As a** Merchant
**I want** to read the current status of my payment by its id
**So that** I learn the final outcome

### US-03: Report a charge outcome

**As a** Provider
**I want** to notify PayFlow of a charge's outcome for a payment id and have every notification acknowledged once PayFlow has recorded its effect
**So that** I stop delivering what PayFlow has and redeliver what it could not record, and the payment reflects the outcome

### US-04: Ignore notifications that change nothing

**As a** Merchant
**I want** a notification about an unknown payment, or about a payment that already has a final status, to change nothing and leave a recorded reason
**So that** the answer I already got stays the answer

### US-05: Survive a provider outage

**As a** Merchant
**I want** my payment to stay processing while the provider is unreachable and still complete once it is back
**So that** a provider outage never loses my payment

### US-06: Charge exactly once

**As a** Merchant
**I want** a repeated charge request for the same payment never to take money twice
**So that** a lost provider reply never double-charges my customer

## 5. Acceptance criteria

### AC-01 (US-01) — happy path

**Given** a recognised merchant sends an amount above zero in a supported currency with an order id
**When** the merchant creates the payment
**Then** the system records a new payment in status processing, returns its payment id and status at once, and schedules exactly one pending charge request for it

### AC-02 (US-01) — error

**Given** a recognised merchant
**When** it creates a payment whose amount, a whole number of minor units, is zero, negative or above 99 999 999 999
**Then** nothing is created and the merchant is told the amount must be a whole number of minor units from 1 to 99 999 999 999

### AC-03 (US-01) — error

**Given** a recognised merchant
**When** it creates a payment in a currency outside the supported set, which is exactly UAH, USD or EUR in upper case (so "uah" is outside it)
**Then** nothing is created and the merchant is told the currency must be one of the supported currencies, which are named

### AC-04 (US-01) — error

**Given** a recognised merchant
**When** it creates a payment with an order id that is empty, made only of whitespace, or longer than 64 characters (counted as Unicode characters, not bytes)
**Then** nothing is created and the merchant is told the order id is required and may be at most 64 characters; an accepted order id is stored exactly as sent

### AC-04b (US-01) — error

**Given** a recognised merchant
**When** it creates a payment in which more than one field is invalid
**Then** nothing is created and the merchant is told about every invalid field in one answer, not only the first

### AC-05 (US-01, US-02) — authorization

**Given** a request that carries no merchant identifier, or one that matches no pre-provisioned merchant
**When** it asks to create a payment or to read one
**Then** the system refuses it, records nothing and reveals nothing about any payment

### AC-06 (US-02) — authorization

**Given** merchant A and a payment that belongs to merchant B
**When** merchant A reads that payment by its id
**Then** merchant A gets exactly the same answer as for a payment that does not exist — the other merchant's payment is never revealed

### AC-07 (US-02) — happy path

**Given** a merchant's own payment
**When** the merchant reads it by its id
**Then** it sees the payment's status, amount, currency and order id: processing while the charge is under way, and the final status once one is reached

### AC-08 (US-02) — error

**Given** a recognised merchant
**When** it reads a payment by an id that is malformed or matches no payment
**Then** the merchant is told no such payment exists

### AC-09 (US-03) — cross-context

**Given** a processing payment whose charge request the provider accepted
**When** the provider notifies a successful charge for that payment id
**Then** the payment becomes succeeded, the provider's notification is acknowledged only after that status is recorded, and the merchant's next read shows succeeded — within 5 seconds of the merchant's create being acknowledged, on every run

### AC-09b (US-03) — error

**Given** a provider notification for a payment
**When** PayFlow is running but cannot record the notification's effect
**Then** the notification is not acknowledged and the payment is unchanged; when the provider delivers it again, it is handled as if it were the first delivery (AC-09, AC-16), or as already final (AC-12)

### AC-10 (US-03) — cross-context

**Given** a processing payment whose charge request has reached the provider, but whose provider acceptance PayFlow has not recorded yet
**When** the provider's success notification for that payment id arrives first
**Then** the payment still becomes succeeded, and recording the acceptance afterwards stores the provider reference and leaves the status succeeded — the notification never sets the provider reference

### AC-11 (US-04) — cross-context

**Given** a provider notification naming a well-formed payment id that no payment has
**When** the provider delivers that notification
**Then** it is acknowledged, no payment changes, and the system writes a structured log entry saying a notification for an unknown payment was ignored, with the payment id it named

### AC-12 (US-04) — domain invariant

**Given** a payment already in a final status
**When** a provider notification for it arrives again, with the same or a different outcome
**Then** it is acknowledged, the payment keeps its final status, and the system writes a structured log entry saying the notification was ignored because the payment is already final, with the payment id

### AC-12b (US-04) — domain invariant

**Given** a processing payment
**When** two final outcomes for it arrive at the same time (two notifications, possibly with different outcomes), or a notification arrives while PayFlow is recording the provider's acceptance
**Then** exactly one final outcome is applied, the first one recorded; the other notification goes down the AC-12 path, and recording the acceptance never changes the status

### AC-13 (US-05) — cross-context

**Given** a processing payment whose charge request cannot get through to the provider, because the connection fails, the provider reports an internal failure of its own, or no reply comes back in time
**When** this lasts for at least three retry intervals and the provider then becomes reachable again
**Then** the payment stays processing the whole time. The same charge request is delivered again after each fixed delay; a retry is never a new charge request. The payment reaches succeeded once the provider is back, and the merchant never sees a failure caused by the outage

### AC-14 (US-06) — domain invariant

**Given** a processing payment whose charge request the provider has already accepted
**When** the charge request for that payment is delivered to the provider again, for whatever reason
**Then** the provider takes the money at most once for that payment and answers the repeat with the original acceptance and provider reference. PayFlow treats that answer as an ordinary acceptance. The payment never holds more than one provider reference, and a different reference never replaces the first one recorded (the conflict is logged)

### AC-15 (US-01) — domain invariant

**Given** a recognised merchant creates a valid payment
**When** the system cannot also record the payment's pending charge request
**Then** no payment is created and the merchant is told to try again — a payment never exists without its charge request

### AC-16 (US-03) — cross-context

**Given** a processing payment
**When** the provider notifies that the charge for that payment id was declined, or that it failed
**Then** the notification is acknowledged, the payment takes that final status (declined or failed), and the merchant's next read shows it

### AC-17 (US-03) — cross-context

**Given** a provider notification that names no payment id, names one that is not a well-formed payment id, or carries an outcome other than succeeded, declined or failed
**When** the provider delivers it
**Then** it is acknowledged, no payment changes, and the system writes a structured log entry saying a malformed notification was ignored

### AC-18 (US-06) — domain invariant

**Given** a payment already in a final status whose charge request has not reached the provider yet, or is waiting for a retry
**When** the system comes to deliver that charge request
**Then** it is not delivered, the charge request is closed, the payment keeps its final status, and the system writes a structured log entry saying why

## 6. Non-functional requirements

| Aspect | Target | Measurement |
|---|---|---|
| Create acknowledged, p95 | ≤ 200 ms | integration test: 100 sequential creates, local stack |
| Read by id, p95 | ≤ 100 ms | same test, 100 reads |
| Create → succeeded | ≤ 5 s from create acknowledgement, on every run | end-to-end test in CI |
| Charge request first delivery attempt | ≤ 1 s after create acknowledgement | end-to-end test timestamps |
| Mock provider success notification (default mode) | sent ≤ 1 s after acceptance | mock timestamps in the end-to-end test |
| Retry after provider unreachable | fixed 2 s delay between deliveries of the same charge request, no attempt cap (cap = step 8) | outage test (AC-13), provider down ≥ 3 intervals |
| Charges per payment at provider | at most 1 | mock counts charges per payment id (AC-14) |
| Final-status regressions | 0 | invariant tests (AC-10, AC-12, AC-12b, AC-18) |
| Throughput / availability | N/A — local portfolio stack; load testing is out of scope (roadmap) | — |

## 6.1 Security / privacy

- **Data classification:** confidential. The system holds payment amounts and merchants' order ids, which are commercial data of a merchant, though not regulated cardholder data.
- **Personal data touched:** none. No payer data is collected. The order id is the merchant's own reference, and merchants must not put personal data in it.
- **AuthZ/AuthN impact:** every merchant action is tied to the merchant recognised on that request. Every merchant-initiated read and write of a payment is filtered by that merchant, and a payment of another merchant is indistinguishable from one that does not exist. Merchant identity travels with the request, never inside payment data, so step 3 replaces how it is established without touching the payment contract. The merchant identifier is not a secret in this step: anyone who knows it can act as that merchant. This is accepted debt until step 3, tolerable only while the stack runs locally. Provider notifications are not authenticated in this step (step 6).
- **Abuse cases:**
  - **Cross-tenant read.** Merchant A reads merchant B's payment id. The system hides that the payment exists, giving the same answer as for no such payment (AC-06).
  - **Id enumeration.** Guessing payment ids reveals nothing beyond "no such payment" for ids the caller does not own (AC-06, AC-08).
  - **Forged notification.** Anyone who can reach the notification intake can mark a processing payment succeeded. This is accepted debt until step 6, acceptable only because the stack runs locally and is not exposed. Final statuses still cannot be overwritten (AC-12), and a payment made final this way is never charged afterwards (AC-18).
  - **Merchant impersonation.** A caller sends another merchant's identifier. Nothing stops this before step 3, which owns proving identity. It is accepted debt under the same local-only condition.
  - **Notification flood for unknown payments.** Each is acknowledged and recorded with a reason. Nothing changes (AC-11), and rate limiting is out of scope (roadmap).
  - **Spam-create.** There is no rate limit in this step; rate limiting is out of scope per the roadmap.
- **Security review:** Required. This step introduces the merchant authorization boundary, plus a knowingly unauthenticated notification intake that step 6 must close.

## 7. Metrics / KPIs

- **Walking-path E2E stability** — baseline: 0 (no path exists), target: 20 of 20 consecutive CI runs green within 2 weeks of merge.
- **Create → succeeded time** — baseline: none, target: ≤ 5 s from create acknowledgement on every one of those CI runs.
- **Payments left in processing after the end-to-end suite** — baseline: n/a, target: 0 on every CI run. Integration tests that deliberately leave a payment processing do not count.
- **Reopen count** — baseline: 0, target: 0 of roadmap steps 3–8 change what this step established (existing input fields and their validation, the five statuses, the existing read fields, merchant scoping, the three rules). Adding inputs, adding read fields and replacing the §3 mechanisms do not count. Checked at each step's ship.

## 8. Open questions

- [ ] Where does merchant identity travel on each request before step 3, so that step 3 swaps only the mechanism? Default now: alongside the request, never in the payment data. — owner: Ksym Owly, due: before sdd:design
- [ ] How does the pre-provisioned merchant come into existence? Default now: as a development/test fixture, not as part of the shipped schema change, so step 3 has nothing to undo. — owner: Ksym Owly, due: before sdd:data-model
- [ ] A notification lost while PayFlow is unavailable leaves the payment processing until step 7. Is this acceptable for the end-to-end test and the demo? Default now: yes, and the end-to-end test starts only once every part reports ready. — owner: Ksym Owly, due: before sdd:design
- [ ] `docs/architecture-map.md` describes provider notifications as signed, which contradicts this step's accepted debt. Should the map say "signed from step 6"? Default now: yes, and the map is corrected alongside design. — owner: Ksym Owly, due: before sdd:design
- [ ] Review R12 (deferred): `internal/grpcapi` and `internal/httpapi` log through the global `slog.Default()` and omit `merchant_id` on TRY_AGAIN / INTERNAL logs. Inject a logger and add `merchant_id` when step 3 reworks the interceptor. — owner: Ksym Owly, due: before sdd:design of step 3
- [ ] Review R13 (deferred): a merchant-lookup failure while the database is down answers INTERNAL, not the retryable UNAVAILABLE / TRY_AGAIN (AC-15). Decide the code with step 3's interceptor. — owner: Ksym Owly, due: before sdd:design of step 3
- [ ] Review R14 (deferred): the worker records the provider reference outside its claim transaction (two connections per loop, SAD §7/§8 say one transaction per attempt). Harmless today via provider deduplication; resolve with the robust worker. — owner: Ksym Owly, due: before sdd:design of step 8
- [ ] Review R15 (deferred): the provider client never checks the acceptance's `payment_id` against the request, so a mismatched acceptance would store a foreign reference. Resolve with the honest provider. — owner: Ksym Owly, due: before sdd:design of step 7
