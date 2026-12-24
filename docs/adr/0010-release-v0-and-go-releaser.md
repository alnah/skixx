# 0010. Release v0 tags and GoReleaser notes

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

The public interface stays unstable until v1.0.0, while tags still need
repeatable archives, checksums, and notes. See `CONTRIBUTING.md`,
`.goreleaser.yml`, `scripts/ensure-v0-release-tag`, `scripts/release-notes`,
`CHANGELOG.md`, `bbb99a3`, and `e794054`.

## Decision

- Use `v0.Y.Z` tags; `ensure-v0-release-tag` validates each tag.
- Gate releases on verification checks.
- Extract published notes from the `CHANGELOG.md` release section.
- Build archives and checksums with GoReleaser for Linux, macOS, and Windows.
- Keep the public interface unstable until v1.0.0.

## Consequences

- Changelog entries are the release notes source of truth.
- A tag without passing checks does not publish.
- Breaking interface changes stay allowed in v0 releases.

## Alternatives considered

- Auto-generate notes from commits: rejected, commit noise and low-signal
  prefixes weaken release notes.
- Start at v1.0.0: rejected, the interface is still changing.
- Manual release uploads: rejected, repeated steps and drift.
