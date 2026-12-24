# 0009. Text extraction with Trafilatura fallback

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

Page text quality matters, but Python and Trafilatura are optional dependencies.
Skixx must still extract visible text on machines without them. See
`README.md`, `internal/extract/extract.go`, `76bb8b7`, and `d56e866`.

## Decision

- Extract page text by default; `--text=false` skips extraction.
- In `auto` mode, prefer Trafilatura and fall back to visible HTML text.
- In `trafilatura` mode, disable the fallback; in `visible` mode, never start
  Python.
- Resolve the Python interpreter from the env override, Skixx venv, then
  `PATH`; never install Python or packages automatically.
- Keep the text budget and treat benchmarks as smoke checks, not rankings.

## Consequences

- Users get better extraction when Trafilatura is installed.
- Runs without Python still produce visible page text.
- Explicit extractor modes make failures and fallbacks predictable.

## Alternatives considered

- Require Trafilatura always: rejected, optional dependency blocks plain use.
- Visible text only: rejected, lower quality on article pages.
- Auto-install Python packages: rejected, hidden system and network changes.
