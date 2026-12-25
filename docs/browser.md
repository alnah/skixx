# Browser operations

This guide is for operators who run browser commands. Run `skixx help browser`
and `skixx schema browser` for the command contract. This note explains the
runtime model and the failure modes.

If this note and the code disagree, the code wins and this note is a bug.

## Isolation model

Skixx uses container isolation for every browser command by default. You must
select host isolation explicitly; Skixx never selects it for you.

| Mode | Runtime | Use |
| --- | --- | --- |
| `container` | Podman or Docker | Default. Untrusted URLs. |
| `host` | Local Moli, Obscura, or Chrome/Chromium | Explicit fallback when no container runtime exists. |

Skixx never falls back to host mode automatically. When the container runtime
is unavailable, every browser command fails with
`browser_isolation_unavailable` and suggests `browser.isolation=host`.

## Engines

Skixx supports three browser engines: `moli` (default), `obscura`, and
`chrome`. Select one with `browser.engine` or `--engine`. Skixx never falls
back to another engine when the selected engine is missing or lacks a
capability. Run `skixx browser engines` to list capabilities, limitations, and
resolved host binaries. `skixx tools check --engine <name>` probes the selected
engine binary and reports engine-specific install hints.

Chrome uses the shared internal CDP client, supports the full command set,
and remains the compatibility engine for headful `--show` sessions. Moli and
Chrome share the internal CDP transport; Rod is no longer a dependency.

Obscura provides stateless stealth page load, screenshot, and raster PDF only.
It rejects persistent sessions and pages, interaction, accessibility, download,
current page capture, manual challenge detection, response metadata, and
headful mode with `browser_capability_unsupported`. Obscura pages end when the
CDP connection closes. The container image requires `OBSCURA_CDP_TOKEN`, binds
CDP on the internal network, and traffic passes through the egress sidecar.
Host mode uses `serve --stealth`, `--storage-dir`, and `--ready-file` on
loopback. Private and loopback destinations stay blocked unless an explicit
test policy opts in.

Direct URL downloads do not need a browser: use `web fetch --raw`. Browser
capture download stays optional and fails on Obscura with a hint to
`web fetch --raw`.

## Container mode

Build the engine images before the first browser command. Each image pins its
engine release and archive checksum by default; build arguments override them
when needed. Container mode selects the default image for the chosen engine
unless `browser.image` is set:
`localhost/skixx/browser-moli:latest`,
`localhost/skixx/browser-obscura:latest`, or
`localhost/skixx/browser-chrome:latest`.

```sh
podman build -f docker/moli.Containerfile -t localhost/skixx/browser-moli:latest .
podman build -f docker/obscura.Containerfile -t localhost/skixx/browser-obscura:latest .
podman build -f docker/browser.Containerfile -t localhost/skixx/browser-chrome:latest .
podman build -f docker/egress.Containerfile -t localhost/skixx/egress:latest .

# Docker
docker build -f docker/moli.Containerfile -t localhost/skixx/browser-moli:latest .
docker build -f docker/obscura.Containerfile -t localhost/skixx/browser-obscura:latest .
docker build -f docker/browser.Containerfile -t localhost/skixx/browser-chrome:latest .
docker build -f docker/egress.Containerfile -t localhost/skixx/egress:latest .
```

Skixx selects the backend from `browser.backend`:

| Value | Behavior |
| --- | --- |
| `auto` | Podman on Linux, Docker on macOS and Windows. |
| `podman` | Podman only. Linux only. |
| `docker` | Docker only. |

Skixx supports the Podman backend only on Linux. For that backend, Skixx
requires rootless Podman (Podman without root privileges) with cgroups v2
(Linux control groups) and checks both before launch, so resource limits are
enforced. Skixx does not fall back to Docker on Linux: Docker Engine there runs
rootful by default and would bypass those checks, so Docker on Linux stays
explicit and the caller verifies its isolation properties. On macOS and
Windows, Skixx uses Docker Desktop, which runs containers in a Linux VM; Skixx
rejects `browser.backend=podman` on those platforms.

Browser container traffic goes through the egress proxy, a network gatekeeper
for browser containers. `browser.network.allow_hosts` and
`browser.network.allow_ports` limit destinations. A blocked HTTP destination
fails with `egress_blocked` and exit code 5. A blocked HTTPS CONNECT tunnel
fails with `navigation_failed` and exit code 4. Host mode does not use this
proxy.

The launcher hardens both containers:

- Browser container: read-only root filesystem, user `1000:1000`,
  `--cap-drop ALL` with `SYS_CHROOT` added, `no-new-privileges`, the seccomp
  profile, a 512 process limit, a 64 MiB `/tmp`, a 1 GiB `/dev/shm`, and only
  the internal network. The launch uses no runtime socket, no privileged mode,
  and no host network.
- Egress sidecar: read-only root filesystem, `--cap-drop ALL`,
  `no-new-privileges`, the seccomp profile, a 128 process limit, and an
  internal plus external network. Published ports bind to `127.0.0.1` only.

Skixx writes the embedded seccomp profile, a Linux system-call filter,
owner-only into each browser profile state directory. Set
`browser.seccomp_profile` to override it. The profile allows the thread and
process syscalls used by Chrome, Moli, Obscura, and V8, including `clone3`.

### Engine image updates

A release watch runs every Monday at 06:17 UTC and on manual dispatch. It
resolves the latest stable Moli and Obscura releases from fixed GitHub
endpoints, downloads the x86_64 Linux archives, computes their SHA-256, checks
Obscura against its published `SHA256SUMS`, and updates
`docker/moli.Containerfile`, `docker/obscura.Containerfile`, and
`docker/THIRD_PARTY_NOTICES.md`. It opens or updates one pull request on branch
`chore/browser-engine-images` with commit message
`build: bump browser engine images`. The pull request body includes the
computed versions, checksums, and release notes links.

Run the same update locally and preview changes without writing files:

```sh
go run ./scripts/refresh-browser-images --dry-run
go run ./scripts/refresh-browser-images
```

The script rejects invalid release tags, missing assets, oversized or malformed
downloads, and checksum mismatches without partial writes. A pull request
opened with `GITHUB_TOKEN` may not trigger other workflows; a maintainer must
re-run CI or configure a GitHub App token before merging.

The Moli image includes Liberation fonts and fontconfig for text rendering.
Moli takes a profile lock under `/home/skixx/moli-profile`, which stays
writable through the profile bind mount while the root filesystem remains
read-only. The Obscura image keeps its storage directory mode `0700`; runtime
token checks reject `OBSCURA_CDP_TOKEN` values shorter than 32 bytes.

## Host mode

Select host isolation explicitly:

```json
{
  "browser": {
    "isolation": "host",
    "bin": "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome"
  }
}
```

`browser.bin` is optional. Skixx resolves the host browser in this order:
`browser.bin`, `SKIXX_BROWSER_BIN`, legacy `ROD_BROWSER_BIN` for Chrome only,
then the engine name on `PATH` or common install paths. An explicit path that
does not exist fails before launch. Moli and Obscura ignore `ROD_BROWSER_BIN`.
The internal `skixx daemon run` command also accepts `--browser-bin`.
The daemon applies its configured host binary only to its configured engine;
requests for another engine resolve that engine independently.
`browser session start --show` opens the browser window on Chrome only; Moli
and Obscura return `browser_capability_unsupported`.

Host mode uses the local network directly. `browser.network.allow_hosts` and
`browser.network.allow_ports` apply to container mode only.

`ROD_NO_SANDBOX=1` disables the Chromium sandbox in host mode. Use it only in
trusted CI or container environments where Chrome cannot start with its sandbox
enabled. Browser host workers terminate through their owned process group on
normal stop. Chrome failures include a bounded stderr tail, and a closed Chrome
CDP connection reports `browser_engine_unavailable` with a sandbox hint in the
separate `error.hint` field naming `ROD_NO_SANDBOX=1` and the daemon log for
confined hosts. The launcher retains a bounded 4 KiB stderr tail in memory for
the browser lifetime so later page and capture failures keep it, while the
inline error message keeps at most 512 bytes with a leading `...` truncation
marker; the tail is not stored in `state.json` and is lost on daemon restart. A persistent session
validates browser CDP and a temporary configured page, including the Network
and Page domains, before reporting `running`, so a renderer or sandbox failure
fails `session start` instead of surfacing on the first page command. The pool
discards a dead browser worker after a fatal transport error and launches a
replacement on the next command.

Every daemon starts a small internal process guard. Browser launchers register
each owned host process and container, and stop tracking it after normal close.
If the daemon exits abruptly, the guard sees its stdin pipe close and kills
tracked host browser process groups and stops and removes tracked containers
before exiting. Persistent state files stay on disk for stale-state recovery.
If the whole service cgroup, container, or machine dies with the guard, no
cleanup process survives; the next daemon reaps stale state, and maintenance
reap removes verified orphan containers.

## Benchmark

Run `go run ./scripts/browser-bench` against a built `skixx` binary to measure
Moli, Obscura, and Chrome on the deterministic local fixture workload. The
recorded baseline is `docs/benchmarks/browser-engines.json`, and the method and
limits are in the ADR 0018 appendix. The harness runs in host isolation because
the production egress policy blocks the loopback fixture for direct HTTP and
metadata paths; those cases record the expected `egress_blocked` policy result.

## Profiles

Profiles use separate state and data directories per engine in host and
container isolation: `profiles/<profile-hash>/<engine>/`. A profile name
belongs to one engine per scope; starting another engine on the same profile
refuses before launch with `browser_engine_profile_mismatch`. The claim stays
after `session stop` while the engine data directory remains. Each state file
also records its engine and rejects a mismatch. Legacy `chrome-data` and state
files migrate into the `chrome` namespace without deleting the legacy copy.
Moli and Obscura never receive Chrome profile files. Switch engines with
`--profile`, or stop and clear the old session when you want a fresh profile
instead of reusing another engine's data.

## State scopes

`--scope` selects browser state for `browser session` commands only:

| Scope | Location |
| --- | --- |
| `local` | `.skixx/browser` in the current directory. |
| `global` | `~/.skixx/browser`. |
| `auto` | Resolved at call time. |

`auto` uses local state when local state exists, then global state when global
state exists, and otherwise local state. `session start` defaults to local
scope; `session status`, `session stop`, and `session connect` default to auto.
A fresh `session start` without `--scope` writes under `.skixx/browser` in the
current directory, never directly into the user home directory.

`browser page` commands follow the session of their profile. They publish
`--scope` as not accepted and reject an explicit value. `browser interact`,
`browser capture`, and `browser inspect` do not accept the flag.

Profiles keep concurrent browser instances separate within a scope. If you omit
`--profile`, Skixx uses the default profile. Names are 1 to 64 characters from
`A-Z`, `a-z`, `0-9`, `.`, `-`, and `_`, and must not start with a dot.

Treat browser state as local operational data. Do not share it across machines
or users. State includes the debugger endpoint, process metadata, and active
page identifiers. A status reports the resolved scope, the requested profile,
and `data_dir`, the state that was found.

## Pages

Skixx limits a session to 8 navigable pages. Skixx lists only `http` and `https`
pages. Chromium internal targets, DevTools, extensions, `about:blank`, and
`file` or `data` documents stay hidden. `browser_page` and `browser_pages` JSON
carry the HTTP `status` of the current navigation, omitted when no navigation
response was recorded. Moli enables its Network domain on every page so
document response events provide the status consistently with Chrome.

Commands that omit `--page` target the active page recorded in state. Skixx
repairs a stale recorded id to the most recently used live page. A named id that
no longer exists fails with `page_not_found` and exit code 1.

## Daemon

Skixx runs one local daemon per runtime directory. Browser commands start it on
demand.

`skixx daemon status` reports `missing`, `stale`, or `running`, plus browser
readiness with `isolation`, `ready`, `reason`, and `hint`. Container isolation
without a container runtime stays `running` with `browser.ready` false and
`browser.reason` set to `browser_isolation_unavailable`.

`skixx daemon stop --yes` waits up to fifteen seconds for the runtime file to
disappear. Without `--yes`, the command fails with `approval_required`. Skixx
treats a missing runtime file, or one left by a dead daemon, as stopped. The
command is idempotent.

The daemon captures `browser.mode` at startup. If a client later uses a
different mode, it fails with `daemon_config_mismatch` and names the daemon stop
command instead of silently applying the old mode. Per-request `--engine`
selection needs no daemon restart.

## Maintenance

| Command | Effect |
| --- | --- |
| `skixx browser maintenance prune` | Remove orphan state, lifecycle files, proxies, and networks; expire inactive pages. Never kills a browser process. |
| `skixx browser maintenance reap --all` | Same non-killing work plus verified stale owned process kills. |

`reap` without `--all` fails with `invalid_arguments` and points at `prune`.
The daemon enforces the same contract for `browser.reap`: `all: false` fails
with `daemon_protocol_error` and leaves maintenance untouched.
Both accept `--dry-run` and `--strict`, and both honor the global `--yes`.

The daemon `reaps` metric counts successful non-dry `browser.prune` and
`browser.reap` commands once each. Dry runs, failed commands, and automatic
daemon lifecycle passes do not increment it.

## Approval

`browser.mode` accepts `readonly`, `interactive`, and `approval`:

| Mode | Behavior |
| --- | --- |
| `readonly` | Denies mutating actions. |
| `interactive` | Allows local mutation without prompts. |
| `approval` | Prompts for configured hosts and critical actions. |

`--yes` records your consent for one invocation. `--no-input` disables prompts
and never grants approval. Without `--yes`, a non-TTY run fails with
`approval_required`.

## Troubleshooting

| Error | Cause | Action |
| --- | --- | --- |
| `browser_isolation_unavailable` | No container runtime, or container mode forced. | Start Podman or Docker, or set `browser.isolation=host`. |
| `egress_blocked` | Destination rejected by policy. | Review the URL, `browser.network.allow_hosts`, and `allow_ports`. |
| `page_limit_reached` | A ninth navigable page was requested. | Close a page or reuse an equivalent URL. |
| `page_not_found` | Named page id is gone. | Run `skixx browser page list` and retry with a live id. |
| `browser_state_unavailable` | Page handle or transport failed. | Run `skixx browser session start`, then retry. |
| `browser_engine_unknown` | Engine name is not `moli`, `obscura`, or `chrome`. | Run `skixx browser engines` and retry with a supported engine. |
| `browser_engine_not_installed` | Selected engine binary or image is missing. | Install the engine, set `browser.bin` or `SKIXX_BROWSER_BIN`, or build the engine image. |
| `browser_engine_unavailable` | Selected engine failed to launch, become ready, or lost its CDP transport. | Inspect the daemon log and engine binary; Chrome failures include stderr and a separate `ROD_NO_SANDBOX=1` hint for confined hosts, then retry. |
| `browser_engine_profile_mismatch` | State belongs to a different engine. | Use the matching engine, a fresh profile, or stop and clear the old session. |
| `browser_capability_unsupported` | Selected engine lacks the command capability. | Use an engine that supports it; the hint names the capability-specific recovery path, and `web fetch --raw` covers direct downloads. |
| `daemon_config_mismatch` | The running daemon uses a different `browser.mode`. | Run `skixx daemon stop --yes` to reload configuration, then retry. |
| `approval_required` | Non-TTY run without consent. | Pass `--yes` from a trusted script, or run interactively. |

## Sources of truth

- `skixx help browser` for command usage, flags, and exit codes.
- `skixx schema browser` for the machine-readable contract.
- `skixx help config` for browser configuration keys.
- `docker/moli.Containerfile`, `docker/obscura.Containerfile`,
  `docker/browser.Containerfile`, `docker/egress.Containerfile`, and
  `docker/seccomp.json` for the container setup.
