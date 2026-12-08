---
status: Draft
owner: "Ksym Owly"
reviewers: ["Tech Lead", "Security Lead"]
updated_at: "2026-11-23"
feature_size: M
---

# API sync report — walking-payment-path

> **Inputs:** [data-model.md](../data-model.md) (present, staged migrations 01–03), [sad.md](../sad.md) (found: `target_surfaces: [backend-service, worker]`, §6 with 7 flows, §8), [spec.md](../spec.md) (found: US-01…US-06, AC-01…AC-18), feature ADRs 0001–0010, repo ADR-0004, [CONTEXT.md](../../../../CONTEXT.md) (repo root; no feature-level glossary).
> **Size / route:** M / standard (from `.size` / `.route`).

## Contract set

`target_surfaces` picks the form (read from the SAD, not re-derived):

| Surface | Interface | Contract file |
|---|---|---|
| `backend-service`: merchant API | gRPC (repo ADR-0004) | [`payflow/v1/payment_service.proto`](payflow/v1/payment_service.proto), **staged**. `implement` promotes it to `api/proto/payflow/v1/` and runs `make generate`. |
| `backend-service`: provider-notification intake | HTTP / JSON (chi) | [`openapi.yaml`](openapi.yaml) |
| Provider boundary (consumed by `worker`, served by the mock, ADR-0001/0006/0007) | HTTP / JSON | [`provider.openapi.yaml`](provider.openapi.yaml) |
| `worker` | async hand-offs, no request/response | [`events.md`](events.md) |

## Deviations from the api-stage defaults

Each deviation follows from an ADR, the SAD or the spec. None was invented here.

| Default | Here | By |
|---|---|---|
| OpenAPI as the main contract | `.proto` for the merchant API, OpenAPI only for the HTTP surfaces | repo ADR-0004 |
| Error envelope `{code, message, details?}`, `code` = `module.error_name` | gRPC: status + `google.rpc.ErrorInfo` (domain `payflow`, UPPER_SNAKE `reason`) + `google.rpc.BadRequest`. HTTP: plain status codes, no body | repo ADR-0004, architecture-map §Conventions, SAD §8 |
| `BearerAuth` global | gRPC: metadata `x-payflow-merchant-id` checked by an interceptor. HTTP: `security: []` everywhere | ADR-0002; spec §3 / §6.1 (notifications unauthenticated until step 6); ADR-0007 (control routes, loopback only) |
| `Idempotency-Key` on a mutating endpoint with an async actor | none. The payment id is the key across the provider boundary. `CreatePayment` is not idempotent in this step | ADR-0006 (option 2 rejected); spec §3 (steps 4–5) |
| `/api/v1/...` URL versioning | gRPC package `payflow.v1`; HTTP `/v1/provider-notifications`, `/v1/charges`; `/control/*` and `/healthz` unversioned (test-only / ops) | derived |
| Cursor pagination | N/A: no list operation | spec §3 (listing is a non-goal) |

## Section A — field origins

| schema_path | origin | confidence |
|---|---|---|
| `CreatePayment` metadata `x-payflow-merchant-id` | data-model.md → `merchants.id` (uuid), ADR-0002 | high |
| `CreatePaymentRequest.amount` (int64, 1 … 99 999 999 999) | data-model.md → `payments.amount` bigint, `payments_amount_check` | high |
| `CreatePaymentRequest.currency` (UAH / USD / EUR) | data-model.md → `payments.currency`, `payments_currency_check`; ADR-0009 | high |
| `CreatePaymentRequest.order_id` (1…64 code points, not only whitespace) | data-model.md → `payments.order_id`, `payments_order_id_check` | high |
| `CreatePaymentResponse.payment` | → `Payment` (below) | high |
| `GetPayment` metadata `x-payflow-merchant-id` | data-model.md → `merchants.id`, ADR-0002 | high |
| `GetPaymentRequest.payment_id` | data-model.md → `payments.id` (uuid); malformed → NOT_FOUND per AC-08 | high |
| `GetPaymentResponse.payment` | → `Payment` (below) | high |
| `Payment.id` | data-model.md → `payments.id` | high |
| `Payment.status` (enum, 5 values + `UNSPECIFIED`) | data-model.md → `payments.status`, `payments_status_check`; the zero value is a proto3 requirement (buf STANDARD) | high |
| `Payment.amount` | data-model.md → `payments.amount` | high |
| `Payment.currency` | data-model.md → `payments.currency` | high |
| `Payment.order_id` | data-model.md → `payments.order_id` | high |
| gRPC `ErrorInfo.reason` values | SAD §8 Error handling (verbatim) | high |
| gRPC `ErrorInfo.domain` = `payflow` | derived. No source names a domain; AIP-193 requires one | medium |
| `BadRequest.field_violations[].field` / `description` | spec AC-02 / AC-03 / AC-04 wording; field names = the request fields | high |
| `receiveProviderNotification.payment_id` | data-model.md → `payments.id`; ADR-0006 | high |
| `receiveProviderNotification.outcome` (succeeded / declined / failed) | data-model.md → `payments_status_check` minus `processing` / `unknown`; AC-17 | high |
| `getHealth.status` / `getMockHealth.status` | existing code `internal/httpapi/router.go`, `internal/mockprovider/router.go` (`{"status":"ok"}`) | high |
| `createCharge.payment_id` | data-model.md → `payments.id` (via `jobs.payment_id`); ADR-0006 | high |
| `createCharge.amount` | data-model.md → `payments.amount` | high |
| `createCharge.currency` | data-model.md → `payments.currency` | high |
| `ChargeAcceptance.payment_id` | derived: echo of the request key (ADR-0006 "original acceptance") | medium |
| `ChargeAcceptance.provider_reference` (minLength 1) | data-model.md → `payments.provider_reference`, `payments_provider_reference_check` (`<> ''`) | high |
| `MockModeChange.mode` (5 values) | ADR-0007 option 1; SAD §5 (no PayFlow column, mock in-memory state) | high |
| `MockPaymentRecord.payment_id` | ADR-0007 ("for a payment id, read …") | high |
| `MockPaymentRecord.charge_count` | ADR-0007; spec §6 NFR "charges per payment at provider" | high |
| `MockPaymentRecord.provider_reference` | spec §1 / SAD §5 (the mock keeps "provider reference … in memory") | high |
| `MockPaymentRecord.attempts[].arrived_at` / `.mode` | ADR-0007 ("every delivery attempt (arrival time and the mode it met)") | high |
| `MockPaymentRecord.notification_sent_at` | ADR-0007 ("the time the success notification was sent"); SAD §10 timing source | high |
| `events.md` `payment.charge_requested.v1` fields | data-model.md → `jobs.*` | high |
| `events.md` `provider.charge_outcome_notified.v1` fields | same as `receiveProviderNotification` | high |

No field has a `low` origin. Two fields are `medium` because the stage derived them, without a source that names them.

## Section B — drift checklist (forward)

1. **Endpoint ↔ data-model** *(core)* — ✓
   - `CreatePayment` writes `payments` + `jobs` in one transaction.
   - `GetPayment` reads `payments` by id and merchant id.
   - `receiveProviderNotification` runs the conditional update and the zero-row read on `payments`.
   - `createCharge` is driven by a `jobs` row and carries `payments` columns. Its answer feeds the `provider_reference` "set if empty" update.
   - `setMockMode` / `getMockPaymentRecord` touch no PayFlow entity. This is **accepted as intended**: the mock is outside PayFlow and keeps its own in-memory state (ADR-0001).
   - `/healthz` (both) are existing ops endpoints, unchanged.
2. **Error code ↔ repo error definitions** *(core)* — ✓, with a note.
   - **No error registry found:** `internal/payment`, `internal/merchant` and `internal/webhook` do not exist yet. The reasons are SAD §8's own list, verbatim (`MERCHANT_UNKNOWN`, `INVALID_PAYMENT`, `PAYMENT_NOT_FOUND`, `TRY_AGAIN`), so they are the contract's proposal until `implement` creates the sentinels.
   - **Sentinel mapping for `implement`:**

     | Sentinel (SAD §5) | gRPC status | Reason |
     |---|---|---|
     | `merchant.ErrUnknownMerchant` | `UNAUTHENTICATED` | `MERCHANT_UNKNOWN` |
     | `payment.ErrInvalid` | `INVALID_ARGUMENT` | `INVALID_PAYMENT` |
     | `payment.ErrNotFound` | `NOT_FOUND` | `PAYMENT_NOT_FOUND` |

   - The sentinel behind `TRY_AGAIN` is not named in SAD §5 (it shows `…`), so `implement` names it.
   - `ErrAlreadyFinal` never reaches gRPC; it stays on the notification path.
3. **Validation ↔ constraint** *(core)* — ✓
   - **Values match the staged DDL:**
     - amount bounds = `payments_amount_check`;
     - currency enum = `payments_currency_check`;
     - order-id rule = `payments_order_id_check`;
     - the five status values = `payments_status_check`;
     - outcome enum ⊂ `payments_status_check`;
     - `provider_reference` minLength 1 = `payments_provider_reference_check`.
   - **No conflicts**, so no stricter value had to be taken.
   - **Proto constraints are comments, not code.** The repo has no protovalidate, and adding it would be a new dependency the design never chose. Enforcement is Go validation (authoritative, every violation at once) with the CHECKs as backstop (repo ADR-0003).
4. **Contract ↔ sequence** *(supporting)* — ✓, see the alt-branch table below. Notes:
   - The SAD said "RPC names, routes and status codes arrive with the `api` stage". This stage fixed them: `CreatePayment`, `GetPayment`, `POST /v1/provider-notifications`, `POST /v1/charges`, `PUT /control/mode`, `GET /control/payments/{payment_id}`.
   - A database failure during the interceptor's merchant lookup, or during the `GetPayment` read, is not drawn in Critical flow 1 or Flow 4. It maps to `INTERNAL` under SAD §8 "anything else". **Accepted:** §8 already covers it, and no AC asks for a different answer.

### sad.md §6 alt-branch → response

| Flow / branch | Response |
|---|---|
| CF1 identifier missing or unknown | `CreatePayment` → `UNAUTHENTICATED` / `MERCHANT_UNKNOWN` |
| CF1 one or more fields invalid | `CreatePayment` → `INVALID_ARGUMENT` / `INVALID_PAYMENT` + `BadRequest` |
| CF1 transaction fails | `CreatePayment` → `UNAVAILABLE` / `TRY_AGAIN` |
| CF1 valid | `CreatePayment` → OK, `Payment{status: PROCESSING}` |
| CF1 notification + read | `receiveProviderNotification` 204; `GetPayment` → OK `SUCCEEDED` |
| CF2 payment already final | no call to `createCharge`; job `skipped` (events.md) |
| CF2 connection fails / internal failure / no reply | `createCharge` `drop` / `503` / `hang` → retryable |
| CF2 provider refuses as invalid | `createCharge` `400` → refused |
| CF2 accepted (first or repeat) | `createCharge` `200` `ChargeAcceptance` |
| CF3 missing / malformed id or outcome | `receiveProviderNotification` 204 (ignored, malformed) |
| CF3 database cannot record the effect | `receiveProviderNotification` 503 (500 on an unexpected error) |
| CF3 one row updated | `receiveProviderNotification` 204 (applied) |
| CF3 no row → no such payment | `receiveProviderNotification` 204 (ignored, unknown payment) |
| CF3 no row → already final | `receiveProviderNotification` 204 (ignored, already final) |
| Flow 4 identifier missing or unknown | `GetPayment` → `UNAUTHENTICATED` / `MERCHANT_UNKNOWN` |
| Flow 4 id not well-formed | `GetPayment` → `NOT_FOUND` / `PAYMENT_NOT_FOUND` |
| Flow 4 no payment (none / foreign) | `GetPayment` → `NOT_FOUND` / `PAYMENT_NOT_FOUND`, byte-identical |
| Flow 4 own payment | `GetPayment` → OK |
| Races: update changed the row / no row changed | `receiveProviderNotification` 204 either way |
| Outage: retryable loop / refused / back and accepts | `createCharge` retryable classes / `400` / `200` |
| Repeated delivery: final meanwhile / still processing (same or different reference) | job `skipped` / `createCharge` `200` original acceptance |

## Section C — back-feed (coverage cross-check)

### Every AC → ≥ 1 operation / response

| AC | Operation → response |
|---|---|
| AC-01 | `CreatePayment` OK `PROCESSING` (+ one `jobs` row, events.md) |
| AC-02, AC-03, AC-04, AC-04b | `CreatePayment` `INVALID_ARGUMENT` / `INVALID_PAYMENT`, one field violation per field |
| AC-05 | `CreatePayment`, `GetPayment` → `UNAUTHENTICATED` / `MERCHANT_UNKNOWN` |
| AC-06, AC-08 | `GetPayment` → `NOT_FOUND` / `PAYMENT_NOT_FOUND`, identical |
| AC-07 | `GetPayment` OK (`status`, `amount`, `currency`, `order_id`) |
| AC-09 | `receiveProviderNotification` 204 applied; `GetPayment` `SUCCEEDED` |
| AC-09b | `receiveProviderNotification` 503 / 500 |
| AC-10 | `receiveProviderNotification` 204 applied, then `createCharge` 200 fills the reference only |
| AC-11 | `receiveProviderNotification` 204 ignored, unknown payment |
| AC-12, AC-12b | `receiveProviderNotification` 204 ignored, already final |
| AC-13 | `createCharge` `drop` / `503` / `hang` → retry after 2 s (events.md); `setMockMode` |
| AC-14 | `createCharge` 200 repeat with the original reference; `getMockPaymentRecord.charge_count` = 1 |
| AC-15 | `CreatePayment` `UNAVAILABLE` / `TRY_AGAIN` |
| AC-16 | `receiveProviderNotification` 204 applied (`declined` / `failed`); `GetPayment` |
| AC-17 | `receiveProviderNotification` 204 ignored, malformed |
| AC-18 | no `createCharge` call (job `skipped`, events.md); `getMockPaymentRecord.charge_count` = 0 |

### Every operation → a user story + ≥ 1 AC

| Operation | US | AC |
|---|---|---|
| `CreatePayment` | US-01 | AC-01…AC-05, AC-15 |
| `GetPayment` | US-02 | AC-05…AC-08 |
| `receiveProviderNotification` | US-03, US-04 | AC-09…AC-12b, AC-16, AC-17 |
| `createCharge` | US-05, US-06 | AC-13, AC-14 |
| `sendProviderNotification` (webhook) | US-03 | AC-09 |
| `setMockMode`, `getMockPaymentRecord` | US-05, US-06 (test infrastructure, spec §1 mock contract) | AC-10, AC-12…AC-14, AC-16…AC-18 |
| `getHealth`, `getMockHealth` | none. **Accepted:** existing ops endpoints, used for e2e readiness (SAD §7) | — |

**Sequence gaps:** none that need an upstream fix. The one undrawn branch (a DB failure on the merchant lookup or read → `INTERNAL`) is covered by SAD §8.

## Decisions taken in this stage

The Owner confirmed both on 2026-11-22.

1. **Mock modes (ADR-0007 delegated the details here).**
   - **Modes that charge:** `hang` takes the charge and remembers the acceptance, but never replies. No notification is sent.
   - **Modes that do not charge:** `unavailable` (503) and `drop` (connection closed).
   - **When a notification is sent:** in `notify` mode, any acceptance (first or repeat) schedules the success notification, unless one was already sent for that payment id.
   - **Why:** one mode then covers both "no reply in time" (AC-13) and "lost acceptance" (AC-14), so the five modes of ADR-0007 suffice. ADR-0007 stays unchanged.
   - **Test consequence:** the AC-13 outage test with `hang` expects `charge_count` = 1, not 0.
2. **Non-JSON notification body.**
   - **Rule:** a body that is not JSON is handled as malformed (AC-17): 204, a log entry with `reason=malformed`, nothing changes.
   - **Why:** this avoids endless provider redeliveries, and refusal stays with step 6.
   - **SAD label:** Critical flow 3's first branch label ("payment id missing or malformed …") is read as including an unparseable body. No sequence edit is needed.

## Findings summary

- **Core:** 3 / 3 ✓.
- **Supporting:** ✓ (one undrawn branch accepted, covered by SAD §8).
- **Flags:** 2, both resolved by the Owner (decisions 1–2 above). No open questions were added.

## Lint

- `buf lint` (STANDARD, the repo's `buf.yaml` rules) on the staged proto is clean. It was run with `buf v1.75.0` against `contracts/` as the module root.
- **OpenAPI lint was not run here:** Spectral needs Node, which is not installed, and the Go-based alternative was not approved in this session. Run `spectral lint contracts/openapi.yaml contracts/provider.openapi.yaml` (or `vacuum lint`) before `tasks`. The repo has no OpenAPI lint target yet. Proposal: add one to `make lint` when `implement` promotes the contract.
