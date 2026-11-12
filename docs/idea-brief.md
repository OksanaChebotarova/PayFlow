---
status: Draft
owner: "oksans.gorobey@gmail.com"
updated_at: "2026-11-10"
depth: "hard"
---

# Idea brief — payflow

## 1. Raw idea

The owner's words, verbatim (the stack line of the original note is omitted here — it belongs to design):

> PayFlow — платіжний оркестратор для портфоліо Middle Go Developer із фокусом на FinTech / Transactions.
> Мета: створити production-minded проєкт, який демонструє знання Go, … транзакційності, конкурентності, ідемпотентності та надійної обробки платежів.
> … Не ускладнюй MVP передчасно. Допомагай будувати реальний проєкт, який я зможу впевнено захистити на Middle Go Developer співбесіді.

And from the interview:

> я не хочу розтягувати сильно, я хочу чітке вирішення проблеми — в нашому випадку це повний шлях оплати.

## 2. Problem

A portfolio project has to survive a Middle-level FinTech interview, where the questions are about what happens when things go wrong: a provider that never answers, a crashed worker, a webhook delivered twice. Most pet projects only show the happy path, so they prove nothing about correctness under failure. The owner's own risks are getting stuck on the hardest part and endlessly rewriting toward an ideal, so the project must stay small and always runnable.

## 3. Users

- **The owner** — builds the project and must defend every decision in an interview.
- **The interviewer / tech lead** — spends minutes, not hours; needs a visible, reproducible proof (a green check in CI, a two-minute demo).
- **The merchant (simulated)** — the client of the orchestrator; sends a payment request and wants exactly one answer: paid or not, and exactly once.

## 4. Why now

No external trigger: no deadline or contract was named. The driver is the owner's job search for a Middle Go role in FinTech, so the cost of delay is personal momentum rather than a closing window.

## 5. Out of scope

- **Holding or splitting money (marketplace / ledger model)** — PayFlow is an orchestrator: money never passes through it, only status does.
- **Second provider and smart routing** — adds breadth, not depth; the MVP proves reliability against one provider.
- **Refunds, voids, merchant-facing webhooks** — each is a new flow; deferred to the advanced phase.
- **Reconciliation, rate limiting, metrics, tracing, load testing** — production polish that does not change the core proof.
- **More than one end-to-end failure scenario in the MVP** — a second scenario is exactly the scope creep the owner wants to avoid.
- **Automatically declaring an unknown payment failed** — the system never guesses the outcome of a money movement.

## 6. Risks

- **The proof is only as honest as the simulated provider.** Assumes the mock can reproduce «timed out, but the money was actually taken»; false if the mock only fails cleanly — then the failure test proves nothing.
- **Getting stuck on the hardest part** (background processing, concurrency) and losing momentum — mitigated by building a thin end-to-end path first.
- **Rewriting toward an ideal** — mitigated by a fixed «done» criterion per step: the step's test is green and the step is not reopened.
- **Unknown outcomes pile up for manual review** — assumes this is rare and visible; the review queue must be easy to inspect, or it becomes a silent black hole.
- **Interviewer never opens the test** — mitigated by a one-command chaos demo and a failure table in the readme.

## 7. Recommendation

Build a payment orchestrator whose MVP is the full payment path plus exactly one end-to-end failure scenario: the provider times out, the worker crashes mid-job, the webhook arrives twice — and the merchant still sees exactly one payment with the correct final status. Work in vertical slices: a walking skeleton first, then one invariant per step, each guarded by its own test. Ship the proof two ways: an integration test in CI for the tech lead and a one-command chaos demo for the live interview.

## 8. Open questions

- How long does the background checker keep asking the provider before handing a payment to manual review (attempts and back-off)? — owner, decide in design.
- Does the simulated provider expose «payment not found» on a status check, and how is that treated? — owner, decide in design.
- Should the readme be English-only, or bilingual for local recruiters? — owner, before the final step.
