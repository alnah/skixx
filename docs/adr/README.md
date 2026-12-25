# Architectural decisions

Decision log for Skixx. An Architectural Decision Record (ADR) captures one
decision, its context, and its consequences. Do not change an accepted record.
A later record replaces an earlier one instead of rewriting it.

| ADR | Decision | Status | Date |
| --- | --- | --- | --- |
| [0001](0001-local-single-user-cli.md) | Local single-user CLI scope | Accepted (backfilled) | 2026-12-24 |
| [0002](0002-explicit-config-and-env-secrets.md) | Explicit config and environment secrets | Accepted (backfilled) | 2026-12-24 |
| [0003](0003-external-tools-adapters.md) | External tools as adapters | Accepted (backfilled) | 2026-12-24 |
| [0004](0004-bounded-work.md) | Bounded resource work | Accepted (backfilled) | 2026-12-24 |
| [0005](0005-local-daemon-boundary.md) | Local daemon boundary | Accepted (backfilled) | 2026-12-24 |
| [0006](0006-owner-only-local-state.md) | Owner-only local state and atomic writes | Accepted (backfilled) | 2026-12-24 |
| [0007](0007-browser-capability-modes.md) | Browser capability modes and approval | Accepted (backfilled) | 2026-12-24 |
| [0008](0008-content-pack-artifact-manifest.md) | Content pack and artifact manifest | Accepted (backfilled) | 2026-12-24 |
| [0009](0009-text-extraction-fallback.md) | Text extraction with Trafilatura fallback | Accepted (backfilled) | 2026-12-24 |
| [0010](0010-release-v0-and-go-releaser.md) | Release v0 tags and GoReleaser notes | Accepted (backfilled) | 2026-12-24 |
| [0011](0011-json-first-cli.md) | JSON-first command output | Accepted | 2026-12-14 |
| [0012](0012-opt-in-http-cache.md) | Opt-in HTTP response cache | Accepted | 2026-12-14 |
| [0013](0013-container-browser-isolation.md) | Container browser isolation by default | Accepted | 2026-12-14 |
| [0014](0014-pin-egress-dials.md) | Pin egress dials to validated addresses | Accepted | 2026-12-22 |
| [0015](0015-count-maintenance-reaps-metric.md) | Count successful maintenance runs in the reaps metric | Accepted | 2026-12-22 |
| [0016](0016-host-browser-discovery.md) | Host browser discovery order | Accepted | 2026-12-24 |
| [0017](0017-exclude-lightpanda.md) | Exclude Lightpanda from browser engines | Accepted | 2026-12-24 |
| [0018](0018-multi-engine-browser.md) | Multi-engine browser architecture | Accepted | 2026-12-24 |

## Format

Each record uses five sections: Status, Context, Decision, Consequences, and
Alternatives considered. Keep records short and specific.
