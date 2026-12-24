# 0003. External tools as adapters

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

Media and document work depends on mature external tools: `yt-dlp`, `ffmpeg`,
`ffprobe`, `pdftotext`, `ocrmypdf`, `tesseract`, and Python with Trafilatura.
Skixx already has explicit discovery and a doctor command. See `README.md`,
`docs/spec.md`, `internal/tools`, `2f3b807`, `4f15839`, and `76bb8b7`.

## Decision

- Wrap external executables behind adapters and consumer interfaces.
- Resolve tools at runtime; do not install or bundle them automatically.
- Report availability through `skixx tools check`.
- Return explicit warnings or errors when a required tool is missing.
- Invoke tools with bounded inputs and write owner-only artifacts.

## Consequences

- The Go binary stays small and avoids native bindings.
- Users manage tool versions and optional Python packages.
- Missing tools fail as actionable reports, not silent degradation.

## Alternatives considered

- Reimplement media and PDF processing in Go: rejected, higher cost and lower
  format coverage.
- Auto-install tools on first use: rejected, hidden network and system changes.
- Native libraries: rejected, build and license complexity across platforms.
