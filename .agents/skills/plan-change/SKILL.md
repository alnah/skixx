---
name: plan-change
description: Frame a change before coding. Use when starting a feature, writing a specification or decision record, planning a vertical slice, or checking design rules.
---

# Plan change

## When to use

- A feature needs a short brief and acceptance criteria.
- A choice is expensive to reverse.
- A design needs a plan before code.
- A task touches several files, packages, or a public contract.

Use `implement-change` after the plan is ready.

## Protocol

1. Read `AGENTS.md`, `docs/spec.md`, `docs/design/README.md`, relevant ADRs in `docs/adr/`, and `docs/architecture/README.md`.
2. Read `docs/agents/go-repos.md` when the task depends on Go behavior, stdlib contracts, toolchain behavior, external tool behavior, or browser engine behavior.
3. Audit the codebase: package boundaries, contracts, existing tests, conventions, and release-note deltas. Use `rg`, `go doc`, `gopls symbols`, `gopls definition`, and `gopls references`.
4. Write a one-page brief: problem, users, scope inside and outside, edge cases, constraints, and definition of done. Put it in an issue, `specs/`, or `docs/spec.md` when durable.
5. Write an ADR for each expensive-to-reverse choice. Follow `docs/adr/README.md` and existing records.
6. Write a design note when trade-offs are not obvious. List options, costs, and consequences.
7. Keep the slice minimal: no speculative feature, dependency, or abstraction. Extract only after a third real use.
8. Split work into vertical slices. Each slice has a test, a visible result, and a handoff to `implement-change`.
9. List open questions and unresolved risks. Do not invent facts.

## Checks

- [ ] Problem and scope stated in plain language.
- [ ] Definition of done is testable.
- [ ] Package boundaries and contracts audited.
- [ ] Expensive decisions recorded in an ADR.
- [ ] Unclear points listed as open questions.
- [ ] Plan fits `AGENTS.md` and existing ADRs.
