# 0008. Content pack and artifact manifest

## Status

Accepted. Backfilled from code and commits that predate the ADR series.

## Context

Callers need one normalized JSON result and a reliable list of written files.
Artifacts can be screenshots, PDFs, downloads, audio, subtitles, or extracted
text. See `README.md`, `docs/spec.md`, `internal/content/pack.go`, and
`fe4c325`.

## Decision

- Return one JSON document per run; success is a `content_pack` with items and
  warnings.
- Report artifacts in the manifest with absolute path, byte count, and content
  type.
- Write artifacts owner-only and keep stdout free of prose.
- Separate `--output PATH` for the JSON document from `--output-file` or
  `--output-dir` for artifacts; reject `-` for file and directory artifacts.

## Consequences

- Downstream tools parse one document and read artifact metadata.
- Callers choose whether they want the JSON document or the artifact body.
- Missing artifacts surface as manifest warnings or errors.

## Alternatives considered

- Print bare file paths as text: rejected, breaks JSON-only stdout.
- One JSON document per artifact: rejected, callers need one result per run.
- Write artifacts wherever the tool defaults: rejected, explicit destinations
  keep effects predictable.
