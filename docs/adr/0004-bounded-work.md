# 0004. Bounded resource work

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

Untrusted pages, providers, and media files can exhaust time, memory, or disk.
Skixx already applies default limits and fails fast on invalid values. See
`internal/limits`, `internal/browser/persistent_lifecycle.go`,
`README.md`, `docs/spec.md`, and `fe4c325`.

## Decision

- Apply default limits: 30 second timeout, 25 MiB download ceiling, bounded
  retries and backoff, 8 navigable pages per session, and a 64 KiB text budget.
- Validate flag and config values before any provider or network call.
- Treat zero-timeout and explicit caps as intentional caller choices where the
  contract allows them.
- Bound retries to connection failures and listed transient HTTP statuses.

## Consequences

- One run cannot grow without bound on time, bytes, pages, or text.
- Callers raise a limit explicitly when a task needs more.
- Defaults stay visible in help and schema.

## Alternatives considered

- Unlimited work by default: rejected, unsafe for untrusted input.
- Per-provider default limits: rejected, harder to reason about and document.
- Retry every failure: rejected, hides permanent errors and adds load.
