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

## [0.3.0] - 2026-12-25

### Added

- Add `skixx browser engines`, per-command `--engine` selection, and engine-aware `tools check`.
- Add an internal daemon process guard that cleans up tracked browser processes and containers after an abrupt daemon exit.
- Add a reproducible browser engine benchmark harness with deterministic local fixtures, crash-safe process metrics, and a recorded baseline report.
- Add a weekly browser engine release watch that updates Moli and Obscura image pins and checksums and opens a pull request for review.
- Add native Moli and Obscura CDP adapters, a shared CDP client, and engine capability descriptors while keeping Chrome compatibility.
- Add browser session, page, interaction, capture, inspection, and maintenance commands with local and container isolation, persistent profiles, page reuse, downloads, challenge warnings, session metrics, and render timings.
- Add Trafilatura text extraction with `--extractor auto|trafilatura|visible`, Python discovery, and visible HTML fallback.
- Add multi-URL `web fetch` batches, a Brave web search freshness filter, raw response body downloads, output directories, and fetch retries.
- Add bounded response metadata with body size, truncation, redirect hops, and timings, plus page link extraction and image format metadata.
- Add PDF page ranges and extraction metadata including source, OCR usage, and page count.
- Add AssemblyAI transcription with upload, polling, diarization, speaker labels, capability reporting, and metadata, alongside the OpenAI provider.
- Add mono audio preparation through `ffprobe` and `ffmpeg` for transcription, with idempotent cleanup.
- Add `podcast transcript` and streaming podcast audio into transcription with provider routing, metadata, and budget reporting.
- Add YouTube metadata input support, automatic subtitle discovery and fallback, and subtitle language validation.
- Add a validated command catalog with `skixx schema` and `skixx help`, JSON help, schema groups, schema guidance, warning and error catalogs, and documented exit codes.
- Add global `--yes` approval, scripted approvals, `--verbose` error causes, root `version`, global and artifact flags, and `tools check --tool` filtering.
- Add stdin input support for local files, bounded temporary files with cleanup, artifact manifests, and absolute artifact paths.

### Changed

- Select hardened container images per browser engine, pin Moli and Obscura release checksums, and enforce engine labels during container reaping.
- Run Chrome through the shared CDP client; host browser processes use owned process groups and the daemon process guard cleans tracked host processes and containers after an abrupt daemon exit.
- Rename the project and Go module from Moth to Skixx.
- Switch the default browser engine from Chrome to Moli.
- Restructure the browser and daemon CLI into resource-oriented command groups.
- Require Go 1.27.5 to build Skixx.

### Removed

- Remove the Rod browser transport, `gson`, and `leakless` dependencies.
- Remove the X provider.
- Remove obsolete page token aliases and no-op global flags.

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
- Validate browser and page CDP readiness, including Network and Page domains, before `session start` reports `running`.
- Classify Chrome CDP transport failures as `browser_engine_unavailable` with bounded stderr retained for the browser lifetime (inline message capped at 512 bytes) and a separate `ROD_NO_SANDBOX=1` hint pointing to the daemon log.
- Discard dead browser pool workers after fatal transport errors and launch replacements on the next command instead of reusing the broken worker.
- Fail with `daemon_config_mismatch` when a client changes `browser.mode` while a daemon is running, with restart guidance.
- Return plain search snippets and plain podcast text instead of markup fragments.
- Validate search, fetch, PDF, audio, and browser inputs before execution; reject remote PDFs, invalid limits, invalid enum values, unsafe URLs, blocked rendered pages, and unsupported flag combinations.
- Retry fetch downloads and `yt-dlp` operations, and report named timeout, max-filesize, and tool failures instead of generic errors.
- Enforce YouTube audio byte limits and keep YouTube artifacts out of the current working directory.
- Normalize transcript units, decode OpenAI text formats, validate OpenAI transcription combinations, and report transcript provider errors and reliable result counts.
- Resolve audio tools from `PATH` and pass Windows system roots to Trafilatura Python.
- Fix podcast feed IDs, support Podcast Index SRT and VTT media aliases, and report unknown episodes.
- Enforce PDF page bounds, cap PDF text bytes with metadata, and reject remote PDF inputs.
- Reject non-HTTP browser targets, deny readonly clicks, normalize page reuse URLs, reject ghost pages and excess page limits, and name stale page targets.
- Capture the current browser page over RPC, carry screenshot scale over RPC, bind accessibility operations to caller context, bound accessibility depth, and expose actionable accessibility ids, bounds, state, and values.
- Preserve egress refusals over the daemon, forward browser egress allowlists, and mount shared container download directories.
- Poll shared container download directories so container downloads are captured reliably.
- Wait for browser readiness at daemon startup, make daemon stop idempotent, support lazy OCI startup, prune stale reaper entries, and require all confirmation for daemon reap.
- Deduplicate error messages, validate global and fetch limits, reject `--raw` with `--text`, reject `--output-file` without `--raw`, and send `-` output to stdout.
- Create artifact parent directories, resolve auto status scope, and send one effective limit across the daemon.
- Fix `tools check` streaming and local input exit behavior.
- Warn on missing subtitle languages, report rate-limited subtitle requests, discover written subtitles, and return existing subtitle paths.
- Redact URL credentials from verbose errors, hide tool command lines in diagnostics, and strip credentials from tool environments.
- Validate config input, the tools directory, and browser profile names before use.
- Filter container maintenance by the requested browser engine and ignore incomplete `.crdownload` and `.part` download files during polling.
- Prevent fetch policy event bursts from overflowing the CDP event buffer and stalling page opens.
- Terminate owned browser process groups after a successful CDP close during stop and shutdown.
- Use an IPv4 loopback fixture host on all platforms and parse Windows tasklist memory separators.
- Use a mock keychain for Chrome launches so unattended macOS runs do not block on Keychain access.

### Security

- Harden browser policy by blocking readonly WebSocket and service worker mutations, rejecting blocked rendered pages, and enforcing container download and egress rules.
- Pin egress connections to validated DNS addresses, reject unpinned custom transports, tighten output file permissions, and redact credentials from diagnostics.
- Update vulnerable Go networking dependencies.
- Pass the Obscura CDP token through an owner-only environment file instead of container arguments.

## [0.2.0] - 2026-05-05

### Added

- Add Brave search provider.
- Add X provider and X username lookup.
- Add YouTube and yt-dlp wrappers.
- Add acquisition primitives.
- Add browser surface.
- Add config file loading.
- Add core CLI contracts.
- Add persistent browser service.
- Add podcast transcription pipeline.
- Add retrying HTTP client.
- Add tool doctor.
- Add web fetch use case.
- Wire CLI orchestration.

### Fixed

- Bound browser capture bytes.
- Default CLI errors to JSON.
- Discover installed browsers.
- Discover yt-dlp at runtime.
- Encode content warnings as arrays.
- Launch persistent browser safely.
- Remove unsupported fetch flags.
- Render CLI errors as JSON.
- Render version argument errors.
- Write persistent downloads.

## [0.1.0] - 2026-05-04

### Added

- Add Brave search provider.
- Add X provider and X username lookup.
- Add YouTube and yt-dlp wrappers.
- Add acquisition primitives.
- Add browser surface.
- Add config file loading.
- Add core CLI contracts.
- Add persistent browser service.
- Add podcast transcription pipeline.
- Add retrying HTTP client.
- Add tool doctor.
- Add web fetch use case.
- Wire CLI orchestration.

### Fixed

- Bound browser capture bytes.
- Default CLI errors to JSON.
- Discover installed browsers.
- Encode content warnings as arrays.
- Launch persistent browser safely.
- Render CLI errors as JSON.
