# Changelog

All notable changes to this project are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and
this project follows [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

Add user-facing entries under `## [Unreleased]` using the sections `Added`,
`Changed`, `Deprecated`, `Removed`, `Fixed`, and `Security`. At release time,
rename the section to `## [X.Y.Z] - YYYY-MM-DD` and add a fresh empty
`## [Unreleased]` after publication. Relative links are rewritten to tag URLs
by `go run ./scripts/release-notes`.

## [Unreleased]

### Added

- Add `skixx browser engines`, per-command `--engine` selection, and engine-aware `tools check`.
- Add an internal daemon process guard that cleans up tracked browser processes and containers after an abrupt daemon exit.

### Changed

- Select hardened container images per browser engine, pin Moli and Obscura release checksums, and enforce engine labels during container reaping.
- Run Chrome through the shared CDP client; host browser processes use owned process groups and the daemon process guard cleans tracked host processes and containers after an abrupt daemon exit.

### Removed

- Remove the Rod browser transport, `gson`, and `leakless` dependencies.

### Fixed

- Count each successful non-dry maintenance command once in the daemon `reaps` metric.
- Align browser documentation with host browser discovery, host egress scope, and the per-session page limit.
- Pass `browser.network.allow_hosts` and `allow_ports` to the auto-started daemon.
- Scope configured host browser binaries to the daemon engine so persistent sessions and managers can switch engines with `--engine`.
- Refuse profiles already owned by another engine before launching a persistent browser.
- Default `browser session start` to local scope and resolve fresh `auto` sessions to local state.
- Return capability-specific hints for `browser_capability_unsupported` instead of always suggesting `web fetch --raw`.
- Report Moli page HTTP status from `Network.responseReceived` by enabling the Network domain on every page, so `browser_page` and `browser_pages` match Chrome.
- Isolate host browser profiles under `profiles/<profile-hash>/<engine>/`, keep engine ownership after stop while engine data remains, and refuse sibling engines before launch.
- Validate a persistent Chrome CDP command before `session start` reports `running`.
- Include bounded Chrome stderr and a `ROD_NO_SANDBOX=1` hint in launch and CDP failure diagnostics.
- Fail with `daemon_config_mismatch` when a client changes `browser.mode` while a daemon is running, with restart guidance.
