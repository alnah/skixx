# 0001. Local single-user CLI scope

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

Skixx serves one local user or one trusted job runner. The specification lists
multi-tenant servers, hosted queues, and databases as non-goals. The threat
model covers one local user. See `docs/spec.md`, `docs/risks.md`, `0592a41`, and
`fe4c325`.

## Decision

- Run as a local CLI. Browser commands use a local daemon started on demand.
- Keep no database, hosted queue, or multi-tenant service.
- Keep state on local disk under the user account.

## Consequences

- The security model covers one local user; no tenant isolation exists.
- State backup and rollback stay local file operations.
- Remote sharing needs an external trusted runner.

## Alternatives considered

- Multi-tenant server: rejected, outside the local content acquisition scope.
- Hosted queue: rejected, adds service operations and tenancy.
- Database: rejected, local JSON and files cover the state needs.
