# 0011. JSON-first command output

## Status

Accepted.

## Context

Coding agents and scripts consume Skixx, and humans call it too. Callers need one
stable document per run, machine-readable errors, and exit codes they can check
without parsing prose.

The alternative is human-first text with an optional `--json`. That design makes
the common consumer path exceptional and forces every caller to opt in.

## Decision

Every data command prints exactly one JSON document per run.

- Success goes to standard output. In a non-interactive run, standard error
  stays empty.
- Failures print one JSON error document to standard error, with `code`,
  `message`, `warnings`, and `hint` or `docs` when guidance exists. Standard
  output stays empty.
- Exit codes are stable and published by `skixx help` and `skixx schema`.
- Content, browser, daemon, and tools results always carry a `warnings` array,
  present even when empty.
- Skixx prints human-readable help as text unless you pass `--json`.
- Skixx publishes `schema_version` in `skixx schema`.

## Consequences

- Callers parse one document shape and one error shape.
- Skixx never mixes prose with machine output on standard output.
- If a JSON shape changes, the schema version must change.
- Keep human-oriented examples in help and docs, not in command output.
- `version`, `schema`, and `--capabilities` documents carry no warnings, because
  they are not data results.

## Alternatives considered

- Human-first text with `--json`: rejected, the main consumer would pay the
  opt-in cost.
- Dual output on one stream: rejected, parsing becomes ambiguous.
- YAML output: rejected, JSON has broader tooling support and no indentation
  sensitivity.
