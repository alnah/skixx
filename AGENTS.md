# AGENTS.md

## Start here

- Read `docs/agents/ai-workflow.md`.
- Read the matching skill in `.agents/README.md` before editing.
- Sources and truth order: `docs/agents/go-repos.md`.

## Verify

- `make quick`: fast format, lint, test, build.
- `make check`: CI-equivalent checks. `make ci` when browser paths change.
- `make cover`: >90% meaningful coverage on changed packages and project, or waiver with rationale.
- `make docs-check`: Markdown text and documentation drift.
- Follow `.agents/skills/implement-change/SKILL.md` for TDD. Gate: `go run ./scripts/tdd-gate`.
- Report the exact command and output. A summary is not evidence.

## Constraints

- Smallest change that satisfies the task. No speculative feature, dependency, or abstraction. No refactor outside scope.
- Never weaken a check or gate. Never commit secrets, credentials, or personal data.
- Wrap errors with context and `%w`. Pass `context.Context` first. Panic only for programmer invariants.
- Accept interfaces, return structs. Define interfaces at the consumer.
- Parse at boundaries into valid types. Fail fast with returned errors.
- Keep `main` thin. Logic lives in `internal/`.
- Prefer files around 500 LOC, max 550. Name files from behavior. Never `tools` or `utils`.
- Names are intention-revealing. Vars from data, bools from state, functions from action, types from thing, constants from value, collections plural.
- Docstrings are short and contract-focused. State inputs, outputs, side effects, edge cases, units, formats.
- Update README, docs, ADRs, and CHANGELOG with behavior changes.
