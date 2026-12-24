# 0005. Local daemon boundary

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

Browser work needs a process that outlives one CLI call and owns policy,
approval, audit, and lifecycle state. A local socket gives one control point
without a network service. See `docs/architecture/README.md`,
`internal/supervisor`, `internal/audit`, `b302cb3`, and `e3f4639`.

## Decision

- Run one local daemon per runtime directory.
- Expose an authenticated local socket with owner-only runtime files.
- Keep browser lifecycle, capability policy, approval, and audit at the daemon.
- Keep the CLI thin: parse, call the daemon, map errors to stable codes.
- Keep non-browser commands usable when browser isolation is unavailable.

## Consequences

- Browser state and audit survive across CLI invocations.
- The daemon owns process cleanup and protocol version checks.
- Same-user access remains inside the local threat model.

## Alternatives considered

- Launch a browser inside each CLI process: rejected, orphan processes and
  duplicated policy state.
- Remote HTTP daemon: rejected, adds network exposure outside the local model.
- Put policy only in the CLI: rejected, callers could bypass it.
