# Architecture

Skixx is a local JSON-first CLI. It combines HTTP acquisition, provider API
clients, external local tools, and an isolated browser daemon.

```mermaid
flowchart LR
  accTitle: Skixx runtime components
  accDescr: CLI, local daemon, isolated browser container, egress sidecar, providers, and local tools.

  User[User or agent] --> CLI[skixx CLI]
  CLI --> Config[Config and environment]
  CLI --> HTTP[Guarded HTTP download]
  CLI --> Tools[External local tools]
  CLI --> Daemon[Local daemon]
  CLI --> Artifacts[Owner-only artifacts]

  HTTP --> Egress[Egress policy]
  Egress --> Providers[Provider APIs and websites]

  Daemon --> Engine[Browser engine pool: Moli, Obscura, Chrome]
  Engine --> CDP[Shared internal CDP client]
  CDP --> Browser[Persistent browser process or container]
  Daemon --> Audit[Audit log]
  Daemon --> EgressProxy[Egress proxy sidecar]
  EgressProxy --> Providers
  Daemon --> State[Owner-only state files]

  Tools --> Files[Local input files and media]
  Tools --> Artifacts
```

## Runtime boundaries

| Boundary | Responsibility | Location |
| --- | --- | --- |
| CLI | Parse flags and config, validate limits, render one JSON document, map exit codes. | `cmd/skixx`, `internal/cli` |
| Configuration | Load explicit JSON config and environment credentials. Reject unknown fields. | `internal/config` |
| HTTP acquisition | Bounded downloads, retries, cache, content type checks, extraction. | `internal/httpdownload`, `internal/httpclient`, `internal/webfetch`, `internal/extract` |
| Egress policy | Validate scheme, port, host allowlist, and resolved addresses. Guard redirect hops. | `internal/egress` |
| Providers | Search, YouTube, podcast, RSS, and transcription adapters. | `internal/websearch`, `internal/youtube`, `internal/podcast`, `internal/rssfeed`, `internal/transcription` |
| Local tools | Discover and invoke `yt-dlp`, `ffmpeg`, `ffprobe`, `pdftotext`, `ocrmypdf`, and `tesseract`. | `internal/tools`, `internal/ytdlp`, `internal/pdf2txt`, `internal/audio` |
| Daemon | Authenticated local protocol, browser lifecycle, approval, audit, browser requests. | `internal/supervisor`, `internal/audit` |
| Browser | Engine selection, capability checks, shared CDP client, profiles, pages, capture, policy enforcement. | `internal/browser`, `internal/browser/cdp`, `internal/oci` |
| Process guard | Tracks owned browser processes and containers and cleans them up when the daemon pipe closes. | `internal/processguard` |
| Containers | Browser image and egress sidecar definitions and runtime specs. | `docker/`, `internal/oci`, `internal/browser` |

## Main flows

- Plain fetch: CLI validates request, downloader validates every hop through
  egress policy, response is bounded and normalized, CLI prints one content pack.
- Browser command: CLI selects an engine, calls the local daemon with its
  token, and the daemon applies mode and approval policy, records audit
  events, and manages the selected Moli, Obscura, or Chrome worker or
  container plus the egress sidecar. Unsupported capabilities fail before
  launch or navigation.
- External tool: tool resolution reports missing dependencies explicitly, then
  the adapter runs the executable with bounded inputs and writes owner-only
  artifacts.
- Release: a `v0.Y.Z` tag runs the release verification job, extracts curated
  notes from `CHANGELOG.md`, then GoReleaser publishes archives, source,
  checksums, and release notes.

## Invariants

- One JSON document per run. Errors stay off stdout.
- Credentials come from the environment only.
- Browser container is the default; missing runtime fails instead of host
  fallback. Browser engine choice is explicit and never falls back to another
  engine.
- The daemon starts an internal process guard over a stdin pipe. Normal close
  untracks resources; abrupt daemon exit closes the pipe, and the guard kills
  tracked host browser process groups and stops and removes tracked containers.
- Browser profiles are namespaced by engine; state records the engine and
  rejects a mismatch.
- State, audit logs, caches, and artifacts use owner-only permissions where
  documented.
- Egress policy applies to plain HTTP, redirects, metadata probes, feeds, and
  browser container traffic.
- Generated contract surfaces stay authoritative: `skixx schema`,
  `skixx help`, and `go doc`.

## Update rule

Update this diagram and the affected boundary in the same change that changes
component structure, process ownership, trust boundaries, or data flow. Keep
one diagram for one question. If a document and the code disagree, the code
wins; fix the document.
