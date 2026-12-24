# 0007. Browser capability modes and approval

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

An untrusted page or prompt injection can push an agent toward clicks, typing,
downloads, or network actions. Skixx needs a safe default and an explicit path
for riskier work. See `internal/browser/policy.go`,
`internal/supervisor/browser_policy.go`, `internal/audit/approver.go`,
`docs/browser.md`, `cbfcab9`, `d989717`, and `60fbb35`.

## Decision

- Default to `readonly` mode; deny mutating methods, clicks, typing, downloads,
  and WebSockets.
- Provide `interactive` for unprompted local mutation and `approval` for
  configured hosts and critical actions.
- Enforce approval and audit at the daemon boundary.
- Treat `--yes` as consent for one invocation; `--no-input` never grants it.
- Fail a non-terminal prompt with `approval_required`.

## Consequences

- Mutating actions need an explicit mode or approval.
- Scripts can opt into consent with `--yes` from a trusted runner.
- Audit records show policy and approval decisions.

## Alternatives considered

- One interactive mode: rejected, no safe default for untrusted pages.
- Prompt inside the CLI: rejected, policy must stay at the daemon boundary.
- Treat `--no-input` as silent consent: rejected, fail-closed keeps safety.
