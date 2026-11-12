---
status: Accepted
owner: "project owner (architect)"
reviewers: []
updated_at: "2026-11-12"
feature_size: ""
ticket: ""
---

# 0001 — Build PayFlow in Go on a single PostgreSQL database

- **Status:** Accepted
- **Date:** 2026-11-12
- **Deciders:** project owner, during the greenfield survey

## Context

PayFlow is a portfolio payment orchestrator meant to be defended in a Middle Go / FinTech interview. The stack is the bones of every later step; changing it later is a rewrite. The choice was made in the idea interview (`docs/spikes.md`) and confirmed in the survey.

## Decision drivers

- The project must demonstrate Go — the target role is a Go developer (`docs/idea-brief.md` §1).
- Correctness under failure needs real transactions, row locking and unique constraints (`docs/idea-brief.md` §2).
- The project must stay small and always runnable; no extra infrastructure without a reason (`docs/idea-brief.md` §6).

## Considered options

1. **Go + PostgreSQL only** — one relational store also serves as the job queue.
2. **Go + PostgreSQL + a message broker (Kafka / RabbitMQ)** — queue outside the database.

## Decision outcome

**Chosen:** Option 1. PostgreSQL gives transactions, `FOR UPDATE SKIP LOCKED` and partial unique indexes, which is everything the invariants need; a broker would add a dual-write problem (payment row vs queued message) that the MVP does not need to prove.

## Consequences

**Positive**
- Payment and its job are written in one transaction — no outbox needed.
- One database container to run locally and in CI.

**Negative**
- The jobs table is polled; throughput is far below a broker's (irrelevant at portfolio scale).

**Neutral**
- A broker can be added later behind the worker without changing the merchant API.

## Links

- Brief: [`../idea-brief.md`](../idea-brief.md) §1, §2, §6
- Map: [`../architecture-map.md`](../architecture-map.md) §Stack
- Related ADR: [0003](./0003-guard-invariants-in-postgres-and-orchestrate-in-go.md)
