# PayFlow

A payment-orchestration service in Go and PostgreSQL. A merchant asks PayFlow to collect a
payment; PayFlow sends the charge to a payment provider and learns the outcome from the
provider's asynchronous notification. The goal is that **every payment ends with exactly one
correct final status**, even when the provider is down, a notification arrives twice, or a
charge request is delivered more than once.

> **Status:** roadmap step 2 of 10, the *walking payment path*. A payment travels end to end,
> from the merchant's request to `succeeded`, against a mock provider. Later steps add
> merchant API keys, idempotent creation, signed webhooks, timeouts → `unknown`, and a
> crash-safe worker. See the [roadmap](docs/roadmap.md).

**Local-only.** Provider notifications are unsigned and the merchant id is not a secret until
roadmap steps 3 and 6. Docker Compose binds every port to `127.0.0.1`; never expose them.

## How it works

```mermaid
flowchart LR
    M[Merchant] -- gRPC :9090 --> API[api]
    API -- payment + charge job --> DB[(PostgreSQL)]
    W[worker] -- claims due jobs --> DB
    W -- POST /v1/charges --> P[mockprovider :8081]
    P -- POST /v1/provider-notifications --> API
```

- **api** — the merchant gRPC API (`CreatePayment`, `GetPayment`) plus an HTTP endpoint for
  provider notifications and `/healthz`.
- **worker** — picks up pending charge requests from a `jobs` table and delivers them to the
  provider. If the provider is unreachable, it delivers the *same* request again every 2 s.
- **mockprovider** — a stand-in payment provider. By default it accepts a charge and sends a
  success notification within 1 s. Tests can switch it to `silent`, `unavailable`, `drop` or
  `hang`.

The three binaries talk only through PostgreSQL and HTTP.

## Rules the system guarantees today

| Situation | What happens |
|---|---|
| Provider is down (refuses the connection, answers 5xx, or never replies) | The payment stays `processing`. The same charge request is retried every 2 s until the provider is back, then the payment succeeds. |
| A charge request reaches the provider twice | The money is taken once. The payment id is the provider's deduplication key. |
| A notification arrives for a payment that is already final | Acknowledged and logged; the status never changes. |
| Two outcomes arrive at the same time | The first one recorded wins. |
| A notification for an unknown payment, or a malformed one | Acknowledged, logged with a reason, nothing changes. |
| Merchant A asks for merchant B's payment | The same answer as for a payment that does not exist. |
| A payment could not be stored together with its charge request | Nothing is created; the merchant is told to try again. |

The rules are enforced in PostgreSQL (constraints and conditional updates), not only in Go, and
are covered by integration tests and the end-to-end scenarios in [`test/e2e/`](test/e2e/).

## Quick start

Requirements: Docker with Compose. For development you also need Go 1.26.

```sh
docker compose up --build
```

This starts PostgreSQL, applies the migrations, seeds two test merchants and runs the three
binaries: gRPC on `localhost:9090`, HTTP on `localhost:8080`, mock provider on `localhost:8081`.

Create a payment and read it back with [grpcurl](https://github.com/fullstorydev/grpcurl). Server
reflection is on, so no `.proto` file is needed:

```sh
grpcurl -plaintext \
  -H 'x-payflow-merchant-id: 01900000-0000-7000-8000-00000000000a' \
  -d '{"amount":1500,"currency":"UAH","order_id":"order-1"}' \
  localhost:9090 payflow.v1.PaymentService/CreatePayment

grpcurl -plaintext \
  -H 'x-payflow-merchant-id: 01900000-0000-7000-8000-00000000000a' \
  -d '{"payment_id":"<id from the answer above>"}' \
  localhost:9090 payflow.v1.PaymentService/GetPayment
```

The first answer says `PAYMENT_STATUS_PROCESSING`; a second later the read says
`PAYMENT_STATUS_SUCCEEDED`.

To watch the system survive a provider outage:

```sh
curl -X PUT -d '{"mode":"unavailable"}' localhost:8081/control/mode
# create a payment: it stays PROCESSING while the worker retries every 2 s
curl -X PUT -d '{"mode":"notify"}' localhost:8081/control/mode
# the next retry succeeds; the payment becomes SUCCEEDED
curl localhost:8081/control/payments/<payment id>   # charge_count is 1
```

The seeded merchants are `01900000-0000-7000-8000-00000000000a` and `…-00000000000b`. Amounts
are whole minor units (1500 = 15.00); the supported currencies are `UAH`, `USD` and `EUR`.

## Development

| Task | Command |
|---|---|
| Build | `make build` |
| Unit tests (no Docker) | `make test` |
| Integration tests (Testcontainers PostgreSQL) | `make test-integration` |
| End-to-end tests (Docker Compose stack) | `make test-e2e` |
| Lint | `make lint` |
| Regenerate gRPC code after a `.proto` change | `make generate` |
| Apply / revert migrations | `make migrate-up` / `make migrate-down` |

Tool versions are pinned in the [`Makefile`](Makefile), and CI runs the same targets.
`make test-e2e` runs its own Compose project (`payflow-e2e`), so stop the demo stack first
(`docker compose stop`).

## Repository layout

```
cmd/                  api, worker, mockprovider: wiring only
internal/payment/     payment rules, service, SQL
internal/worker/      job queue and delivery loop
internal/webhook/     provider-notification handling
internal/provider/    provider HTTP client
internal/mockprovider/ the mock provider
internal/grpcapi/     merchant gRPC transport and error mapping
internal/httpapi/     HTTP router (notifications, /healthz)
api/proto/            the gRPC contract; gen/ is generated from it
migrations/           goose SQL migrations
test/e2e/             end-to-end scenarios against Docker Compose
docs/                 roadmap, architecture, ADRs, feature specs
```

## Documentation

- [Roadmap](docs/roadmap.md): the ten steps and what is next.
- [Architecture map](docs/architecture-map.md) and [foundation ADRs](docs/adr/).
- [Glossary and invariants](CONTEXT.md).
- Walking payment path: [spec](docs/features/walking-payment-path/spec.md),
  [architecture](docs/features/walking-payment-path/sad.md),
  [decisions](docs/features/walking-payment-path/adr/),
  [changelog](docs/features/walking-payment-path/_ship/changelog.md).
