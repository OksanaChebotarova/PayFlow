---
status: Accepted
owner: "project owner (architect)"
reviewers: []
updated_at: "2026-11-12"
feature_size: ""
ticket: ""
---

# 0002 — Organize code by domain package and ship three binaries

- **Status:** Accepted
- **Date:** 2026-11-12
- **Deciders:** project owner, during the greenfield survey

## Context

Every roadmap step lands in some package, and parallel roadmap waves only stay conflict-free if steps map to separate packages. The headline failure scenario also needs a worker that can crash independently of the API (`docs/idea-brief.md` §7).

## Decision drivers

- Roadmap steps should map onto separate code zones so waves can run in parallel (`docs/roadmap.md` §Execution path).
- "Worker crashes mid-job" must be a real process death in the demo, not a simulation (`docs/idea-brief.md` §7).
- Keep the MVP small — no structural ceremony beyond what the service needs (`docs/idea-brief.md` §1).

## Considered options

1. **Package by domain** — `internal/payment`, `internal/merchant`, `internal/webhook`, `internal/provider`, `internal/worker` plus transport packages; light file-level layering inside each.
2. **Full hexagonal per module** — `domain/ app/ infra/ ports/` sub-folders in every module.
3. **Layer-first** — top-level `handlers/ services/ repositories/ models/`.

Binaries: **three `cmd/` entries** (`api`, `worker`, `mockprovider`) vs one binary with sub-commands vs a single process.

## Decision outcome

**Chosen:** package by domain, with three binaries. It is idiomatic Go, keeps file count low, and lines up one package per roadmap zone; three binaries let `make chaos` kill the worker container while the API keeps serving, and keep the fake provider out of the production binaries.

## Consequences

**Positive**
- Roadmap steps touch mostly disjoint packages.
- Real process isolation for the crash scenario.

**Negative**
- The "domain does not know about the database" boundary is kept by discipline (file split, consumer-declared interfaces), not enforced by folder structure.
- Three `main.go` files and three Compose services instead of one.

**Neutral**
- A package can later be split into hexagonal sub-folders without moving it.

## Links

- Brief: [`../idea-brief.md`](../idea-brief.md) §7
- Map: [`../architecture-map.md`](../architecture-map.md) §Module inventory
- Related ADR: [0004](./0004-serve-merchants-over-grpc-and-webhooks-over-http.md)
