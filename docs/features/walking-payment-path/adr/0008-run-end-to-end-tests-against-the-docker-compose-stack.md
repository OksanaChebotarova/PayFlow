---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0008 — Run end-to-end tests against the docker compose stack

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

This step's goal is an automated end-to-end check proving that a payment travels from create to a final status through every part of the system (spec §2). The architecture map says end-to-end tests run against all three binaries. Later steps lean on the same harness: step 8 kills the worker mid-job, and step 9 combines a timeout, a worker crash and a duplicate notification in one scenario. The KPI is 20 of 20 consecutive green CI runs, each within 5 s from create acknowledgement to succeeded (spec §7).

## Decision drivers

- Spec §2: the path is proven "through every part of the system with no manual step".
- Spec §7 KPIs: 20/20 green CI runs; create → succeeded ≤ 5 s on each.
- Steps 8–9 need to kill and restart individual binaries during a scenario.
- Tests must read the binaries' structured logs (AC-11, AC-12, AC-17, AC-18 assert log entries) and reach the mock's control endpoints (ADR-0007).

## Considered options

1. **The docker compose stack** — the end-to-end suite brings up `docker-compose.yml` (images built from the repo's `Dockerfile`), talks to the services through their loopback-published ports, reads logs from the containers, and kills or restarts a service with compose when a scenario needs it.
2. **Built binaries as subprocesses** — the suite runs `go build` for the three binaries, starts PostgreSQL with Testcontainers and runs the binaries as child processes on free loopback ports.

## Decision outcome

**Chosen:** Option 1. The end-to-end check exercises exactly what the demo runs: the same compose file, images, Dockerfile, migration job and service wiring. "It works in the tests" then also means "it works in `docker compose up`". Killing or restarting one service (steps 8–9) is a single compose command.

## Consequences

**Positive**
- One topology for demo and tests; a broken Dockerfile, compose wiring or migration job fails CI instead of the demo.
- Scenarios that crash a service use `docker compose kill` / `start`, the same on every OS the developer uses.
- The local-only port binding (§2) and the compose environment variables (§7) are tested for real.

**Negative**
- Building the images adds minutes to each end-to-end run; CI needs layer caching to stay tolerable.
- Ports are fixed by the compose file: the suite cannot run while the demo stack is up, and scenarios cannot run in parallel. Together with ADR-0007's global mock mode, end-to-end scenarios run sequentially against one stack.
- Log assertions go through container logs (`docker compose logs` or a log consumer), which is slower and coarser than reading a child process's stdout.
- Container start-up and scheduling add jitter on slow CI runners; the 5 s budget starts at the create acknowledgement, so start-up is excluded, but a cold worker can still eat into it. The suite therefore waits for readiness first (§7).

**Neutral**
- The exact harness — testcontainers-go's compose module, or a `make` target that runs `docker compose up --wait` before `go test` — is a `tasks`-stage choice. So is a separate build tag (e.g. `e2e`) that keeps `make test-integration` from building images every time.
- Merchant fixtures must exist in the compose database before the suite runs; how they get there is spec OQ-2 (data-model stage).

## Links

- Spec: [[../spec.md]] §2, §7 (KPIs), §8 OQ-3
- SAD: [[../sad.md]] §7
- Related ADR: [[0007-control-the-mock-provider-through-test-only-http-control-endpoints]], [[0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract]]
