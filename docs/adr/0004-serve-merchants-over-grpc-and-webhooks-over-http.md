---
status: Accepted
owner: "project owner (architect)"
reviewers: []
updated_at: "2026-11-12"
feature_size: ""
ticket: ""
---

# 0004 — Serve merchants over gRPC and receive provider webhooks over HTTP

- **Status:** Accepted
- **Date:** 2026-11-12
- **Deciders:** project owner, during the greenfield survey

## Context

`docs/spikes.md` assumed a chi REST API (`POST /payments`). During the survey the owner chose gRPC for the merchant-facing API to show it in the portfolio. Provider webhooks are plain HTTP POSTs with a signature, so an HTTP server stays regardless.

## Decision drivers

- The owner wants gRPC experience visible in the portfolio.
- Webhooks from a provider are HTTP by nature (`docs/spikes.md` S5).
- The contract must be explicit and typed so tests and clients agree on it.

## Considered options

1. **HTTP/JSON for merchants + webhooks** — one chi server, OpenAPI contract, JSON error envelope.
2. **gRPC for merchants + HTTP for webhooks** — `.proto` contract with buf, chi only for webhooks and health.

## Decision outcome

**Chosen:** Option 2. Errors follow the gRPC standard: status codes (`NOT_FOUND`, `ALREADY_EXISTS`, `FAILED_PRECONDITION`, `UNAUTHENTICATED`, `INVALID_ARGUMENT`) plus `google.rpc.ErrorInfo` with a stable machine `reason`. The API key travels in request metadata and is checked by a server interceptor.

## Consequences

**Positive**
- Strictly typed contract, generated client for tests and the demo.
- Error model is a recognised standard rather than a custom envelope.

**Negative**
- Two servers in the `api` binary (gRPC + HTTP) and a code-generation step (`buf generate`) checked in CI.
- Unusual for a public payment API, where REST is the norm — be ready to explain the choice.
- Demo calls use `grpcurl` or a small Go client instead of `curl`.

**Neutral**
- How the idempotency key is carried (request field vs metadata) is left to the idempotency feature's design.
- A REST gateway can be added later without changing the domain packages.

## Links

- Spikes: [`../spikes.md`](../spikes.md) S1, S5
- Map: [`../architecture-map.md`](../architecture-map.md) §Stack, §Conventions
- Related ADR: [0002](./0002-organize-code-by-domain-with-three-binaries.md)
