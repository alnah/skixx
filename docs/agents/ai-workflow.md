# Agent workflow

This guide explains how to work with a coding agent in Skixx. The rules stay provider-agnostic. A human reviews and decides.

## Before you start

1. State the goal, scope, and acceptance criteria in an issue, specification, or short prompt.
2. Give the agent `AGENTS.md`, the matching skill from `.agents/README.md`, relevant ADRs, `docs/spec.md`, and the files to change.
3. Read `docs/agents/go-repos.md` when the task depends on Go behavior, stdlib contracts, external tool behavior, or browser engine behavior.
4. Ask for a plan before code when the change affects several files or a public contract.
5. Keep secrets, credentials, personal data, and production logs out of prompts and commits.

## Reference repositories

Reference repositories stay outside the Skixx checkout. Clone them into a temp directory owned by the contributor:

```sh
repo_root="${TMPDIR:-/tmp}/skixx-agent-repos"
mkdir -p "$repo_root"
git clone https://github.com/golang/go.git "$repo_root/golang.go"
```

Follow `docs/agents/go-repos.md` for Go, external tool, and browser engine roles, truth order, and commands. Never add reference checkouts to Git, and never treat a shallow clone as proof of old wiki content.

## While you work

1. Read the matching skill before editing. Follow its protocol and checks.
2. Use the TDD gate from `.agents/skills/implement-change/SKILL.md`:

```sh
go run ./scripts/tdd-gate start \
  --feature <id> \
  --tests '**/*_test.go' \
  --test-cmd '<focused go test>' \
  --check-cmd 'make check'
```

3. Keep test and production changes in their allowed phases.
4. Run the smallest useful command after each step. Keep the command and output as evidence.
5. Review the diff for hidden changes, new dependencies, and silent removals.
6. Ask the agent for the exact command and output. A summary is not evidence.

## Before review

1. Run `make check` and `make docs-check`. Run `make ci` when browser paths change.
2. Update documentation, ADRs, diagrams, and `CHANGELOG.md` in the same change.
3. Start a fresh review session with the diff, tests, contracts, `.tdd/evidence/review.md`, `.tdd/evidence/review.diff`, and repository rules. Do not share the author's chat history.
4. Check for secrets and new dependencies.
5. Put the command and output in the pull request.

## Rules

- Never let an agent merge, deploy, approve its own work, or weaken a gate to pass a check.
- Give an agent the smallest permission set it needs. Do not point it at `.env`,
  daemon runtime files, or logs that may contain credentials. Do not share
  `.tdd/evidence/` when its logs may contain secrets.
- Treat generated code and documentation as untrusted input.
- Record expensive-to-reverse decisions in an ADR.
- Use existing conventions before adding new ones.
- Keep one intention per change.
- Measure the workflow in your own work. Results vary by task, tool, and experience.
