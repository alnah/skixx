# 0018. Multi-engine browser architecture

## Status

Accepted. Amends ADR 0013 and ADR 0016.

## Context

Skixx browser commands currently use Chrome or Chromium through Rod. The engine
choice is implicit, the profile layout is Chrome-shaped, and every install pays
the Chrome image and runtime cost.

Skixx needs three engines with clear roles:

- Moli as the light default with CDP, persistent pages, native PDF text,
  downloads, and a persistent profile.
- Obscura for stealth with stateless page load, screenshot, and PDF only.
- Chrome for broad compatibility and headful work.

Engine choice must stay explicit. Silent fallback hides a missing engine or a
security downgrade. Browser commands also need one contract across engines:
capabilities, errors, profiles, containers, and state files must not depend on
the engine chosen.

Moli and Obscura do not match Chrome one-to-one. Moli has no GUI. Obscura drops
pages when the CDP connection ends, has no browser download, and lacks some
metadata and live-page capabilities. Skixx needs a capability contract rather
than a large interface that pretends every engine supports every command.

## Decision

- Supported engines are `moli`, `obscura`, and `chrome`. The default is `moli`.
  ADR 0017 excludes the fourth candidate from code, images, and tests.
- Selection uses `browser.engine` plus `--engine` override. No per-engine
  subcommands. `skixx browser engines` lists engines, default, capabilities, and
  limitations. `skixx tools check` probes the configured or requested engine.
- Engine and capability validation runs before state load, launch, or network
  traffic. Errors stay explicit and never fall back:
  - `browser_engine_unknown`
  - `browser_engine_not_installed`
  - `browser_engine_unavailable`
  - `browser_capability_unsupported`
  - `browser_engine_profile_mismatch`
- Capabilities are declared per engine and enforced at the daemon boundary:
  stateless page, screenshot, PDF, response metadata, persistent sessions,
  persistent pages, interaction, accessibility, download, current page capture,
  manual challenge, request policy, and headful.
- Moli supports the full command set except headful. It launches with `serve`,
  `--lazy`, `--resource`, `--profile-dir`, host loopback, and a reserved port.
  Every page enables the Network domain so `Network.responseReceived` supplies
  the document HTTP status that Moli omits from performance metrics.
- Obscura supports stateless page, screenshot, PDF, and page-level request
  policy. It rejects persistent sessions, persistent pages, interaction,
  accessibility, download, current capture, manual challenge, response metadata,
  and headful with `browser_capability_unsupported`. Host mode uses `--stealth`,
  `--storage-dir`, `--ready-file`, and loopback bind. Container mode uses a CDP
  token, keeps CDP on the internal network, and blocks private networks unless
  an explicit test policy opts in.
- Chrome keeps full compatibility and headful `--show`. Chrome launch failures
  keep a bounded stderr tail retained in memory for the browser lifetime, and
  closed CDP connections report `browser_engine_unavailable` with a structured
  hint naming `ROD_NO_SANDBOX=1` and the daemon log for confined hosts.
  Persistent start validates browser and page CDP readiness, including the
  Network and Page domains, before reporting `running`. The pool discards a
  worker after a fatal transport error instead of reusing a dead connection.
- Interfaces split into narrow capability interfaces for pages, interaction,
  accessibility, download, metadata, PDF, current capture, challenge, and
  stateless work. Services compose only the capabilities they need. Missing
  capability returns an engine-aware error.
- Profiles live under `profiles/<profile-hash>/<engine>/` in host and container
  isolation. Each engine keeps its native data format. Skixx control state stays
  JSON in `state.json` and `lifecycle.json`; Skixx adds no SQLite dependency. A
  profile name belongs to one engine per scope, including after stop while the
  engine data directory remains, and state files record the engine and reject a
  mismatch before launch. Legacy Chrome state and `chrome-data` migrate into the
  `chrome` namespace without deletion and without copying into Moli or Obscura.
- JSON uses `browser_pid`; legacy `chrome_pid` stays readable from old state.
  Host binary discovery prefers `browser.bin`, then `SKIXX_BROWSER_BIN`, then
  legacy `ROD_BROWSER_BIN` for Chrome, then engine names and install paths.
  Moli and Obscura ignore `ROD_BROWSER_BIN`. The daemon applies its configured
  host binary only to its configured engine; other engines resolve their own
  executable. Daemon health reports the active `browser.mode`; a client with a
  different mode fails with `daemon_config_mismatch` instead of silently using
  the startup mode.
- Direct URL download stays on `web fetch --raw`. `browser capture download`
  stays an optional browser capability for clicks, scripts, and session data.
  Moli and Chrome support it. Obscura returns `browser_capability_unsupported`
  with a hint to `web fetch --raw`.
- Moli and Chrome share one internal CDP client built on
  `github.com/coder/websocket`. Chrome uses the shared client; Rod, gson, and
  leakless are removed.
- Each engine has its own hardened container image:
  `localhost/skixx/browser-moli:latest`,
  `localhost/skixx/browser-obscura:latest`, and
  `localhost/skixx/browser-chrome:latest`. Common isolation rules stay:
  read-only root, non-root user, cap drop, seccomp, pids limit, tmpfs, internal
  network, loopback publish only, and egress sidecar policy.
- The daemon starts an internal process guard in its own session or process
  group and talks to it over a stdin pipe. Launchers register owned host
  processes and containers, and unregister them after normal close. Abrupt
  daemon exit closes the pipe; the guard kills tracked host process groups and
  stops and removes tracked containers. A guard start failure fails daemon
  startup instead of running without orphan protection.
- Policy, approval, audit, egress, page limits, and owner-only artifacts remain
  at the daemon boundary for every engine.
- A reproducible Skixx benchmark measures functional success, p50 and p95
  latency, cold and warm start, RSS or PSS, CPU, image and binary size, profile
  size, error codes, and artifact hashes before defaults are locked.
- A weekly release watch and local script refresh Moli and Obscura image pins
  through fixed GitHub endpoints, bounded archive downloads, archive validation,
  and published Obscura checksums. Pull requests opened with `GITHUB_TOKEN`
  require a maintainer CI re-run or a GitHub App token.

## Consequences

- Moli becomes the default only after its adapter, image, profile migration,
  and benchmark pass. Chrome stays available with `--engine chrome`.
- Users can choose stealth with `--engine obscura` and accept stateless limits.
- Capability errors are specific and predictable, and no command silently changes
  engine.
- Profiles are isolated per engine. Switching engines does not reuse cookies or
  storage, and legacy Chrome profiles remain safe.
- Skixx owns a small CDP client, removes Rod, gson, and leakless after Chrome
  migration, and adds an internal process guard for abrupt daemon exit.
- Three images and engine integration tests add build and maintenance work.
- State JSON gains `engine` and `browser_pid`, and old `chrome_pid` state stays
  readable.
- Download remains split between direct raw fetch and optional browser capture.
- Light default and container portability improve after Moli becomes default.

## Alternatives considered

- Keep Chrome as the only engine: rejected. It blocks the lighter default and
  the stealth path.
- Use one large engine interface with unsupported methods returning empty data:
  rejected. It hides capability gaps and complicates tests.
- Fall back to Chrome when an engine is missing: rejected. It hides config and
  install errors and can bypass the chosen isolation expectations.
- Use per-engine subcommands: rejected. It duplicates the command tree, schema,
  and help surface.
- Store profiles in one shared format or import Chrome data into Moli: rejected.
  Engine formats differ, imports are partial, and a failed import can corrupt
  trust in the default profile.
- Add SQLite to Skixx control state: rejected. The control state is small,
  single-user, and already uses atomic JSON writes.
- Remove browser download entirely: rejected. It drops click, script, and
  session downloads that direct fetch cannot express.
- Build one container image with all engines: rejected. It increases image size,
  license surface, and process-specific runtime dependencies for no default
  benefit.
- Trust vendor benchmarks for the default choice: rejected. Skixx needs its own
  workload and reproducible measurements.

## Appendix: measured browser benchmark baseline

Measured on 2026-12-25 with host isolation on the same machine
(`darwin/arm64`), 10 repetitions per command, and pinned engine binaries:
Moli `1.1.35`, Obscura `0.2.9`, Chrome `159.0.8154.113`. The machine had no
compatible running container runtime for the amd64 engine images, so
`image_size_bytes` is recorded as `null` and container image validation stays a
Phase 13 Linux merge-gate check. The raw report is
`docs/benchmarks/browser-engines.json`.

| Engine | Binary bytes | Daemon start | Cold start | Warm start | Profile bytes |
| --- | ---: | ---: | ---: | ---: | ---: |
| Moli | 107,978,416 | 27.6 ms | 165.1 ms | 88.6 ms | 8,192 |
| Obscura | 76,308,672 | 26.3 ms | 126.3 ms | 53.7 ms | 0 |
| Chrome | 349,152 executable | 27.4 ms | 416.9 ms | 325.8 ms | 7,376,932 |

Chrome binary size is the launcher executable path; its app bundle and image
are larger.

| Command | Moli p50/p95 | Moli peak RSS | Obscura p50/p95 | Obscura peak RSS | Chrome p50/p95 | Chrome peak RSS |
| --- | --- | ---: | --- | ---: | --- | ---: |
| `web_fetch` | 7.6/8.3 ms | 70.5 MiB | 7.1/8.2 ms | 67.7 MiB | 7.5/16.7 ms | 984.5 MiB |
| `web_fetch_render` | 61.7/160.8 ms | 124.3 MiB | 53.9/57.5 ms | 68.0 MiB | 71.2/360.5 ms | 2,045.4 MiB |
| `browser_page_open` | 47.8/64.5 ms | 140.3 MiB | capability error | 69.0 MiB | 45.4/77.2 ms | 2,471.8 MiB |
| `browser_screenshot` | 49.0/117.7 ms | 159.8 MiB | 24.4/33.7 ms | 83.6 MiB | 65.3/95.0 ms | 2,477.8 MiB |
| `browser_pdf` | 32.6/35.5 ms | 161.0 MiB | 27.1/27.4 ms | 83.9 MiB | 46.1/50.3 ms | 2,390.6 MiB |
| `browser_metadata` | 7.6/8.0 ms | 161.0 MiB | capability error | 83.9 MiB | 8.3/9.6 ms | 2,391.9 MiB |
| `browser_accessibility` | 17.7/43.2 ms | 172.2 MiB | capability error | 83.9 MiB | 18.0/18.5 ms | 2,491.5 MiB |
| `browser_interaction` | 16.6/46.4 ms | 172.9 MiB | capability error | 83.9 MiB | 17.0/19.8 ms | 2,489.2 MiB |
| `browser_download` | 76.7/94.6 ms | 173.8 MiB | capability error | 84.0 MiB | 72.3/74.6 ms | 2,492.4 MiB |

All command cases met their expected outcome for 10 of 10 repetitions. The
`web_fetch` and `browser_metadata` loopback cases record `egress_blocked` because
production egress policy rejects the local fixture for direct HTTP and metadata
probes; browser-rendered, screenshot, PDF, accessibility, interaction, and
download cases exercised the fixture directly. Obscura served only supported
stateless render, screenshot, and raster PDF operations and returned
`browser_capability_unsupported` for every other benchmarked command.

Moli startup and peak memory stayed below the Chrome baseline, and its profile
stayed small. Article artifact hashes were stable per engine for screenshot
(`b72f1a3b8dc9...` Moli, `12ee4f0c1cb6...` Obscura, `1da4312b5bea...` Chrome)
and download (`27245f356850...`); PDF hashes varied with generated document
metadata. The macOS process table lacks PSS, so `peak_pss_bytes` is `null` and
`peak_rss_bytes` sums per-process RSS, which double counts shared Chrome pages.
Repeated page opens completed with 100 percent success and no orphan process;
Moli page-open RSS delta was 2.8 MiB, while Chrome summed RSS moved with its
multi-process renderer lifecycle.
