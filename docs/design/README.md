# Design rules

These rules apply to changes across Skixx. They state how boundaries, types,
dependencies, and side effects stay predictable.

## Parse at the boundary

CLI flags, configuration files, provider responses, feeds, webpages, PDFs,
media metadata, and daemon requests are untrusted input.

- Validate syntax, ranges, enums, and unknown fields at the edge.
- Convert raw input into types that carry the invariant into the core.
- Reject unsupported configuration fields instead of ignoring them.
- Keep the core on validated values; repeat checks only when a boundary can be
  crossed again.

Examples: `internal/config` parses JSON config, `internal/cli` validates flags
and output destinations, and `internal/egress` validates destinations before
network use.

## Keep decisions behind boundaries

- Put likely-to-change integrations behind consumer-side interfaces or small
  adapters: HTTP transport, clock, sleeper, resolver, container runtime,
  approval, audit recorder.
- Keep business rules and result shaping independent from Cobra, process,
  filesystem, and network details where practical.
- Pass dependencies as arguments. Avoid package globals except stable constants
  and documented test seams.
- Make goroutine, process, container, browser, and file lifetimes explicit.
  Close or stop owned resources and propagate contexts.

## Separate behavior from side effects

- Prefer pure functions for parsing, normalization, policy decisions, schema
  construction, and result shaping.
- Keep disk, network, clock, randomness, process launch, and telemetry at the
  edges.
- Use atomic writes for state files and owner-only modes for state, audit
  logs, caches, and artifacts.
- Bound external work: timeouts, byte ceilings, retry budgets, page limits,
  extraction budgets, and process reaping.

## Preserve the JSON contract

- One JSON document per run. Success on stdout; error on stderr with empty
  stdout.
- Publish commands, flags, schemas, warnings, errors, and exit codes through
  `skixx schema` and `skixx help`.
- Treat warning codes and error codes as stable contracts. Match on code, not
  prose.
- Keep human prose out of machine output.

## Security and isolation

- Credentials come from the environment only.
- Egress policy checks scheme, userinfo, port, host allowlists, and resolved
  addresses before network use.
- Guarded HTTP clients ignore `HTTP_PROXY` and `HTTPS_PROXY`. A proxy would
  resolve destinations outside the egress policy, so the pinned transport
  disables proxying and keeps every dial validated.
- Browser isolation defaults to a container. Host mode is explicit.
- Approval rules and audit recording stay on the daemon boundary.
- Do not let an agent approve, merge, or deploy its own change.

## Documentation and decisions

- Record expensive-to-reverse choices in `docs/adr/`.
- Use `skixx schema`, `skixx help`, and `go doc` as the generated source of
  truth.
- Update the specification, design, architecture, and changelog when behavior
  or a public contract changes.
- Keep this document short. Add a focused note under `docs/` only when the
  content is stable, not derivable from generated references, and too long for
  the README.

## Checklist

- [ ] Input parsed and validated at the boundary.
- [ ] Errors wrapped with context and cause.
- [ ] `context.Context` passed first and not stored.
- [ ] Resource lifetimes and cleanup explicit.
- [ ] Limits, timeouts, and size bounds applied.
- [ ] JSON contract, schema, and help updated together.
- [ ] Tests target observable behavior and failure paths.
- [ ] Decision recorded when expensive to reverse.
