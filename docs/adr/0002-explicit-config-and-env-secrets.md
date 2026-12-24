# 0002. Explicit config and environment secrets

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

Operators need repeatable settings without hidden state. Credentials must stay
out of files that users share or copy. See `README.md`, `docs/spec.md`,
`internal/config`, `fe4c325`, and `2d53101`.

## Decision

- Load a JSON config file only when the caller passes `--config PATH`.
- Reject unknown fields and invalid values at the boundary.
- Apply precedence: flags, then config file, then environment, then defaults.
- Read credentials from environment variables only; keep config non-secret.

## Consequences

- Runs stay predictable; no implicit config file changes behavior.
- A typo in a config key fails fast instead of being ignored.
- Secret handling stays in the process environment.

## Alternatives considered

- Auto-load a config file from the working directory or home: rejected, hidden
  inputs make runs harder to reproduce.
- YAML or TOML config: rejected, JSON matches the machine output and needs no
  extra parser.
- Store secrets in the config file: rejected, files leak more easily than the
  environment.
