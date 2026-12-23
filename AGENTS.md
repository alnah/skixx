# AGENTS.md

## Principles

- KISS: keep it simple and stupid.
- YAGNI: no speculative feature, dependency, or abstraction.
- AHA: avoid hasty abstractions; wait for evidence.
- Rule of Three: extract after three real repetitions; data stays WET.
- DRY: on behaviors.
- WET: on data structure.
- Order: KISS and YAGNI first; use Rule of Three and AHA before abstractions; apply SOLID at proven boundaries.
- Boy Scout Rule: leave touched code and docs better; keep the change scoped.
- Clear is better than clever.
- Happy path to the left: early returns and minimal indentation.
- Principle of Least Astonishment: behavior follows existing conventions and names.
- Tell, Don't Ask: after boundary parsing, objects own their decisions.
- Principle of Least Knowledge: avoid reaching through object chains.
- Composition over inheritance: compose behavior; Go has no class inheritance, use embedding only for behavior or interface forwarding.
- SOLID: apply SRP, OCP, LSP, ISP, and DIP by behavior and boundaries, not ceremony or speculative interfaces.
- Accept interfaces, return structs.
- Define interfaces at the consumer.
- The bigger the interface, the weaker the abstraction.
- A little copying is better than a little dependency: copy data or tiny helpers; never duplicate behavior.
- Parse, Don't Validate: parse at boundaries into valid types before domain logic.
- Fail Fast: reject invalid input at boundaries with returned errors; panic only for programmer invariants.
- Errors are values: wrap with context and `%w`; handle errors once.
- Make the zero value useful.
- Don't communicate by sharing memory; share memory by communicating.
- Package names carry context; avoid stutter.
- Keep main thin: wiring only; logic lives in `internal/`.

## Source of truth

- Explore: audit codebase, documentation, and reference sources before a task; respect language and tech idioms.
- Codebase: repository root.
- Documentation: `README.md`, `docs/`.
- Go sources: `docs/agents/go-repos.md`; clone reference repositories into system temp per `docs/agents/ai-workflow.md`, never into the repository.
- Truth order: exact project version and deps, source, tests, examples, release notes, API diffs, official prose; web search last.
- Reading rule: read task-relevant sources; spec for language, memory model for concurrency, release and API diffs for version behavior, stdlib docs, source, and tests for touched packages.
- Caution: never treat `Effective Go` as sufficient or current on its own.
- Practices: use Go wiki review, test, and concurrency comments; prefer consumer interfaces; wrap errors with context and `%w`; `panic` only for exceptional invariants; pass `context.Context` first; make goroutine and resource lifetimes explicit; reuse documented concurrency-safe clients, pools, transports, and compiled objects; close or stop owned resources; pass context to logging and telemetry when available.

## Skills

- Catalog: `.agents/README.md`.
- Plan: `.agents/skills/plan/SKILL.md`.
- Code and TDD: `.agents/skills/code/SKILL.md`; gate `go run ./scripts/tdd-gate`; see `docs/quality/tdd-gate.md`.
- Commit: `.agents/skills/commit/SKILL.md`.
- Docs: `.agents/skills/docs/SKILL.md`.
- Verify: `.agents/skills/verify/SKILL.md`.
- Deliver: `.agents/skills/deliver/SKILL.md`.
- Text: `.agents/skills/text/SKILL.md`.
- Workflow: read `docs/agents/ai-workflow.md` before using any skill; it defines planning, evidence, review, and handoff rules.
- Follow the skill checks; report gaps against repository rules.

## Files

- LOC: prefer ~500 LOC with +/-10% tolerance (up to ~550 LOC); refactor/split as needed.
- Filename: never generic names like `tools` or `utils`; never prepend the module name in the filename; always think what does the file to define its name.

## Symbols

- Style: always intention-revealing, one meaning, stable style, readable; never vague, misleading, noisy.
- Vars: always from data.
- Bools: always from state/question.
- Functions: always from action.
- Classes/Types: always from thing.
- Constants: always from fixed value.
- Collections: always from plural.
- Event: always from event, effet.

## Docstrings

- Style: always short, specific, behavior-driven, about contract, clear on inputs/outputs/side-efects/edge cases, state units and formats.

## Verification

- Checks: `make check`; see `.agents/skills/verify/SKILL.md` and `docs/quality/testing.md`.
- Coverage: `make cover`; require >90% meaningful coverage for changed packages and overall project unless waived with rationale.
- Text and docs: `make docs-check`; see `docs/agents/ai-workflow.md`.
