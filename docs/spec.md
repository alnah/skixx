# Project specification

This file states the project goals, requirements, and boundaries that guide
each change. Feature details live in the generated contract or in an ADR when
the change is expensive to reverse.

## Purpose

Skixx is a command-line tool for content acquisition. It finds, fetches,
extracts, transcribes, and normalizes web and media content as JSON.

Developers, maintainers, and coding agents use the CLI in local scripts and
trusted job runners. Downstream tools consume the JSON output.

## Problem

Content lives across websites, search providers, YouTube, podcasts, PDFs, and
local audio files. Each source has its own API, format, limits, and failure
mode. Coding agents and scripts need one stable machine-readable contract
instead of one parser per provider.

Skixx keeps no provider response cache and no database by default. This
respects content creators and provider terms while keeping local runs
stateless.

## Goals

- Return exactly one JSON document per run, with stable error codes and exit
  codes published by `skixx schema` and `skixx help`.
- Acquire content from web, images, videos, YouTube, podcasts, PDFs, local
  audio, and browser pages behind one CLI.
- Bound untrusted input and outputs: URL destinations, downloads, captures,
  text extraction, transcription files, and provider responses.
- Run browsers in a container by default and never fall back silently to host
  mode.
- Keep local state, artifacts, audit logs, and daemon access owner-only.
- Keep checks deterministic through `make check` and CI.

## Non-goals

- Multi-tenant server or hosted queue.
- Provider response cache or database enabled by default.
- Automatic host browser fallback when a container runtime is missing.
- Guarantee of content quality, legality, or rights for third-party content.
- Backport of security fixes to older v0 releases without explicit notice.
- Human approval or merge by an AI agent.

## Requirements

### Functional

- `skixx schema` publishes commands, flags, schemas, warning codes, error
  codes, examples, and exit codes without network access or credentials.
- Data commands write success JSON to stdout and failure JSON to stderr;
  stdout stays empty on failure.
- `web fetch` accepts 1 to 20 URLs, preserves successful siblings on partial
  failure, and exits non-zero only when every URL fails.
- Browser commands use container isolation by default, select Moli (default),
  Obscura, or Chrome explicitly, and honor mode, scope, profile, approval,
  capabilities, and page limits. Container browser traffic honors egress
  policy; host mode is explicit and bypasses the egress proxy. No command
  silently falls back to another engine.
- `--yes` records consent for one invocation; `--no-input` never grants
  approval.
- Artifacts are written with owner-only permissions and reported through a
  content pack manifest.

### Non-functional

- Credentials come from environment variables only.
- Guarded HTTP paths and browser container traffic validate destinations
  against egress policy, including redirect hops, private addresses, and
  allowed hosts and ports.
- Tests cover public behavior, boundaries, error paths, and concurrency where
  relevant.
- Browser integration tests run on Linux, Windows, and macOS in CI.
- Releases use `v0.Y.Z` tags and publish only after verification gates pass.
- State writes are atomic and state permissions stay owner-only.

## Constraints

- Go 1.27.5, matching `go.mod`.
- Local CLI or trusted job runner. The threat model covers one local user.
- Moli, Obscura, Chrome, Chromium, Podman, Docker, Python, Trafilatura,
  `yt-dlp`, `ffmpeg`, `ffprobe`, `pdftotext`, `ocrmypdf`, and `tesseract` are
  optional external dependencies. Missing tools produce explicit reports and
  warnings. The browser engine adapters use the shared internal CDP client;
  Rod is not a dependency.
- The v0 public interface is unstable until v1.0.0.
- Browser container isolation needs Podman on Linux or Docker on macOS and
  Windows.
- Rollback restores backups; it does not migrate state forward.

## Acceptance criteria

- `make check` passes without pending format, lint, type, test, build, coverage,
  vulnerability, or release-config failures.
- `make ci` passes including browser-tag tests.
- Behaviour changes include tests for happy paths, failure paths, and edge
  cases.
- Expensive-to-reverse choices have an ADR in `docs/adr/`.
- Public contract changes update `skixx schema`, `skixx help`, tests, and the
  affected documents together.
- A release tag publishes only through the verified release workflow.

## Open questions

- None recorded. Add owner and due date when an open point appears.

## Related documents

- Architecture: `docs/architecture/README.md`
- Design rules: `docs/design/README.md`
- Decisions: `docs/adr/README.md`
- Risks and limits: `docs/risks.md`
- Browser operations: `docs/browser.md`
- Rollback: `docs/rollback.md`
- Contribution flow: `CONTRIBUTING.md`
- Security policy: `SECURITY.md`
