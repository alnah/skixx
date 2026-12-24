# 0006. Owner-only local state and atomic writes

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

State, artifacts, audit logs, caches, and runtime files can hold sensitive
operational data. Partial writes after a crash can corrupt them. See
`docs/spec.md`, `docs/rollback.md`, `internal/cli/artifact_destination.go`,
`internal/browser/defaults.go`, `internal/supervisor/runtime.go`, and
`internal/audit`.

## Decision

- Write state, artifacts, audit logs, caches, and runtime files owner-only.
- Use atomic writes for state files.
- Treat browser state as local operational data; do not share it across users
  or machines.
- Rollback restores backups and does not migrate state forward.

## Consequences

- Other local users cannot read Skixx state files.
- Crashes avoid half-written state records.
- An older version may need a restored backup when state changes.

## Alternatives considered

- World-readable temp files: rejected, local data leakage.
- Forward migrations on rollback: rejected, rollback must not mutate state.
- Loose permissions with documentation: rejected, permissions enforce the rule.
