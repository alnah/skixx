# TDD phase gate

`go run ./scripts/tdd-gate` enforces the red, green, and refactor phases around
one implementation session. The model can make mistakes; the gate checks the
files, hashes, and command results.

## Setup

The harness needs a clean working tree and a commit. It tracks state in
`.tdd/`, which is ignored by Git.

```sh
go run ./scripts/tdd-gate start \
  --feature <id> \
  --tests '**/*_test.go' \
  --test-cmd '<focused test command>' \
  --check-cmd 'make check'
```

Example:

```sh
go run ./scripts/tdd-gate start \
  --feature browser-reap \
  --tests '**/*_test.go' \
  --test-cmd 'go test ./internal/browser' \
  --check-cmd 'make check'
```

Use `--tests` more than once for several patterns. Use `--red-failure-regex`
when the test runner needs a specific failure marker, so a compile error does
not count as red. `--max-attempts` defaults to 3.

## Phase rules

| Phase | Command | Allowed changes | Gate |
| --- | --- | --- | --- |
| Red | `go run ./scripts/tdd-gate red` | Test files only | At least one test changed; focused test exits non-zero; no production file changed |
| Green | `go run ./scripts/tdd-gate green` | Production files only | Test hashes match the red snapshot; focused test passes; check command passes; attempts bounded |
| Refactor | `go run ./scripts/tdd-gate refactor` | Production files only | Test hashes match; check command passes; no new behaviour |
| Review | `go run ./scripts/tdd-gate review` | Read only | Writes `.tdd/evidence/review.md` and `review.diff` for a fresh session |

`go run ./scripts/tdd-gate status` prints the phase, base commit, attempts, and
changed files.

## Red test quality

A non-zero exit alone does not prove a red test. A syntax error or an import
error is not a red test. Set `--red-failure-regex` for the test runner failure
text, or have a human read the failure before the green phase.

For business rules, security, and bug fixes, a human or a fresh test-only
session reviews the red test. The author of the implementation does not
approve its own test.

## Isolation

The gate checks `git diff --name-only` and test file hashes. It does not prevent
an agent from editing a file and reverting it. Add these layers:

- Deny or read-only rules for test paths during green and refactor in the
  agent permissions.
- Sandbox or container with test files mounted read-only for untrusted agents.
- Pre-commit and pre-push hooks for fast local checks. `git commit --no-verify`
  bypasses them.
- CI and branch protection as the final remote gate, when the plan allows it.

## Fresh review

After `refactor`, start a new session. Give it `.tdd/evidence/review.md`,
`.tdd/evidence/review.diff`, the tests, the contracts, and the repository
rules. Do not give it the author's chat history. The reviewer reports findings.
A human decides and merges.

## Limits

- The gate knows test paths from `--tests` patterns. Configure them per stack.
- The gate records local evidence in `.tdd/evidence/`. Do not commit it if logs
  may contain secrets.
- The gate cannot prove that a test is meaningful. Human review, mutation
  testing, or adversarial checks remain necessary.
