---
name: project-code
description: Implement an approved plan with the deterministic TDD phase gate. Use when writing code for a feature or bug fix, proving a red test, making green production changes, or refactoring code and tests.
---

# Project code

## When to use

- A specification, design, interfaces, and tests are ready.
- A feature needs one testable vertical slice.
- A bug fix needs a failing test before production code.
- Code or tests need a behavior-preserving cleanup.

Use `project-plan` first when the problem, decision, or design is open. Use `project-verify` after the cycle.

## Protocol

1. Read `AGENTS.md`, the approved plan, relevant ADR, design note, and `docs/quality/testing.md`.
2. Read `docs/agents/go-repos.md` before relying on Go language, stdlib, or toolchain behavior.
3. Start the local gate from a clean working tree and commit:

```sh
go run ./scripts/tdd-gate start \
  --feature <id> \
  --tests '**/*_test.go' \
  --test-cmd '<focused go test>' \
  --check-cmd 'make check'
```

The gate stores state and evidence in `.tdd/` and keeps local only. It does not run in CI.

### Specs and Architect

- Input: user request and codebase.
- Audit package boundaries, contracts, existing tests, and release-note deltas.
- Use `rg`, `go doc`, `gopls symbols`, `gopls definition`, and `gopls references`.
- Output: specifications, contracts, and todos.
- Do not write tests or production code in this phase.

### Red and QA

- Edit test files only.
- Run `go run ./scripts/tdd-gate red`.
- Use `testing`, `httptest`, `fstest`, `slogtest`, fuzz, coverage, and race guidance when relevant.
- Prove failure with a focused `go test` command. A compile or import error does not prove a red test; use `--red-failure-regex` or review the failure.
- Assert public behavior, contracts, boundaries, happy paths, sad paths, and edge cases. Avoid coupling to private structure or incidental formatting.
- Output: failing tests that survive refactoring.
- Do not touch production code and do not run green.

### Green and Dev

- Edit production files only.
- Run `go run ./scripts/tdd-gate green`.
- Prefer minimal code, standard library first, consumer-side interfaces, explicit errors, and context propagation.
- Use `go doc`, `gopls definition`, `gopls references`, and `gopls implementation`.
- Wrap errors with context and `%w`; handle errors once.
- Keep attempts bounded. If the repair budget is exhausted, stop and escalate to a human.
- Output: focused test and `make check` pass.
- Do not edit tests and do not start refactoring.

### Refactor-code and Expert Dev

- Edit production files only.
- Run `go run ./scripts/tdd-gate refactor`.
- Improve names, boundaries, and structure without changing behavior.
- Apply SOLID at proven boundaries, Tell Don't Ask, Principle of Least Knowledge, and Clear is better than clever.
- Use `gopls symbols`, `gopls definition`, `gopls references`, `gopls implementation`, `gopls prepare_rename`, and `gopls rename`.
- Never use raw search and replace for a symbol rename when `gopls rename` applies.
- Do not edit tests.

### Refactor-tests and Expert QA

- Edit tests only in a separate session or cycle.
- Use `gopls symbols`, `gopls definition`, `gopls references`, `gopls prepare_rename`, and `gopls rename`.
- Keep fixtures small, failures explicit, and helpers intention-revealing.
- Keep tests refactor-resistant and focused on behavior.
- If a test change alters behavior, start a new gate cycle; never edit tests during green or refactor.

### Expand and Architect

- Start a new gate cycle after the feature review.
- Use bugs, missed branches, fuzz seeds, race findings, coverage gaps, and edge cases as inputs.
- Add regression tests before production fixes.
- Repeat the red, green, and refactor cycle.

### Review

- Run `go run ./scripts/tdd-gate review`.
- Hand `.tdd/evidence/review.md`, `.tdd/evidence/review.diff`, tests, contracts, and repository rules to a fresh session or a human.
- Do not give the reviewer the author's chat history.
- The reviewer reports findings; a human decides and merges.

## Go refactor tools

- Symbols: `gopls symbols <file>`.
- Definition: `gopls definition <file>:<line>:<column>`.
- References: `gopls references <file>:<line>:<column>`.
- Implementation: `gopls implementation <file>:<line>:<column>`.
- Rename check: `gopls prepare_rename <file>:<line>:<column>`.
- Rename: `gopls rename -w <file>:<line>:<column> <new-name>`.
- Imports: `gopls imports <file>` or `goimports -w -local github.com/alnah/skixx .`.
- Format: `gopls format <file>` or `gofmt -w .`.
- Diagnostics: `gopls check <file>`, `go vet ./...`, `go tool golangci-lint run`.

## Checks

- [ ] Red proof exists and the failure is meaningful.
- [ ] Production files did not change during red.
- [ ] Test files did not change during green or refactor.
- [ ] Focused test and `make check` pass.
- [ ] Review evidence is written under `.tdd/evidence/`.
- [ ] `.tdd/` and logs are not staged or committed.
- [ ] No secret, token, or personal data is in the diff.
