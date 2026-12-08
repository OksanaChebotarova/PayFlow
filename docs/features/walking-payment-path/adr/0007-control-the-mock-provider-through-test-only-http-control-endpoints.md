---
status: Accepted
owner: "Ksym Owly"
reviewers: ["Tech Lead"]
updated_at: "2026-11-17"
feature_size: "M"
ticket: "docs/roadmap.md step 2 — walking payment path"
---

# 0007 — Control the mock provider through test-only HTTP control endpoints

- **Status:** Accepted
- **Date:** 2026-11-17
- **Deciders:** Ksym Owly (Owner), with Claude during the design walk

## Context

The mock provider's behaviour is part of this step's contract (spec §1). By default it accepts a charge request and sends a success notification within 1 s. Tests must be able to switch it to "accept and stay silent" and then deliver notifications themselves (AC-10, AC-12, AC-16, AC-17). They must make it unreachable in the three ways AC-13 names: the connection fails, the provider reports an internal failure, no reply comes in time. They must also count charges per payment id (AC-14). ADR-0001 keeps the mock outside PayFlow, reachable only over HTTP, with its state in memory. The end-to-end tests of this step and of steps 6–9 all drive the mock the same way.

## Decision drivers

- Spec §1 mock contract and AC-13's three failure kinds; spec §6 NFR "charges per payment at provider: at most 1 — mock counts charges per payment id".
- ADR-0001: HTTP contract only, no shared Go types with PayFlow, state in memory (so the mock must not be restarted mid-scenario).
- `docs/architecture-map.md`: end-to-end tests run against all three binaries.
- Local-only constraint (§2): unauthenticated test endpoints are tolerable only on a loopback-bound port.

## Considered options

1. **Control endpoints on the mock binary** — a separate `/control` route group: set the behaviour mode (`notify` default, `silent`, `unavailable` → 5xx, `hang` → no reply until the client gives up, `drop` → connection closed without a reply) and, for a payment id, read the charge count, every delivery attempt (arrival time and the mode it met) and the time the success notification was sent; the default mode comes from configuration. Tests deliver notifications to PayFlow's intake themselves.
2. **Mock as an in-process Go library** — tests start `internal/mockprovider` with `httptest.Server` and drive it through Go methods; the binary exists only for the demo.

## Decision outcome

**Chosen:** Option 1. End-to-end tests then drive the real mock binary, exactly as a provider sits beside PayFlow. The mock keeps its in-memory charge state for the whole scenario. AC-13's three failure kinds map one-to-one onto modes. Step 7 adds its decline and timeout scenarios as further modes on the same switch.

## Consequences

**Positive**
- The same binary serves the demo and the tests; nothing about the mock is tested only in-process.
- Outages are simulated without restarting the mock, so AC-14's per-payment charge count survives the scenario (ADR-0001's in-memory state).
- Tests talk to the mock over HTTP only, so ADR-0001's boundary holds in test code too.

**Negative**
- The control endpoints are unauthenticated. They are acceptable only because the mock's port is bound to `127.0.0.1` (§2, §7); they must never ship in a non-local deployment.
- The mode is global to the mock process: end-to-end scenarios that need different modes cannot run in parallel against one mock. They run sequentially, or each gets its own mock process.

**Neutral**
- Integration tests of `internal/provider` and `internal/worker` can still use a small `httptest` fake; this ADR governs the mock binary and the end-to-end tests.
- Exact paths and payloads of `/control` are fixed by the `api` stage as part of the mock's contract.

## Links

- Spec: [[../spec.md]] §1 (mock behaviour), AC-10, AC-12, AC-13, AC-14, AC-16, AC-17
- SAD: [[../sad.md]] §5, §7
- Related ADR: [[0001-keep-the-mock-provider-outside-payflow-behind-the-provider-http-contract]]
