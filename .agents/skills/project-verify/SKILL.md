---
name: project-verify
description: Verify a change, debug a failure, and prepare a fresh review. Use when writing tests, fixing a bug, checking coverage or race behavior, or reviewing a pull request.
---

# Project verify

## When to use

- A behaviour change needs a test.
- A bug needs a reproducible failure.
- A feature depends on network, browser, filesystem, or external tools.
- A pull request is ready for review.

## Protocol

1. Read `AGENTS.md`, `docs/quality/testing.md`, `docs/quality/review.md`, and the matching plan or ADR.
2. For a bug, write a failing test before changing production code. Use `project-code` with the TDD gate.
3. Test public boundaries and edge cases: `0`, `1`, `N`, empty, malformed input, timeout, cancellation, duplicate events, and permission failures.
4. Use small in-memory fakes or real fixtures. Use `httptest`, `fstest`, `slogtest`, fuzz, coverage, and race checks when relevant.
5. Keep tests refactor-resistant: assert observable behavior, contracts, and stable output. Avoid private structure, call order, and incidental formatting.
6. Run the verification loop:
   - `go test ./...`
   - `go test -race ./...`
   - `make check`
   - `go test -coverprofile=coverage.out ./...` when coverage changes
   - `go run ./scripts/check-coverage coverage.out 90`
   - `make ci` when browser paths change
7. Coverage rules:
   - Require greater than 90% meaningful coverage for changed packages and overall project unless waived with rationale.
   - Keep meaningful coverage in `internal/...`; keep `cmd/...` thin and test wiring, flags, config loading, startup, shutdown, exit paths, and error propagation.
   - Inspect uncovered changed lines, critical paths, error paths, concurrency paths, and `cmd/...` regressions.
   - Use Codecov as a diff and trend signal, never as a substitute for test design.
   - Never move logic into `cmd/` to avoid tests; extract it into `internal/` and test it there.
8. Debug methodically: reproduce, isolate, state a hypothesis, prove it, fix the cause, keep the regression test. Use `git bisect` when needed.
9. Review with a fresh session or human. Give the diff, tests, contracts, repository rules, and TDD evidence when present. Do not share the author's chat history.
10. Record the exact command and output in the pull request.

## Checks

- [ ] Every bug fix has a failing test that passes after the fix.
- [ ] Happy paths, failure paths, boundaries, and error propagation are covered.
- [ ] Race and coverage evidence exist when relevant.
- [ ] No swallowed error, dead assertion, or private-detail coupling remains.
- [ ] Review evidence is fresh and focused on design, behavior, and security.
- [ ] No gate was weakened to pass.
