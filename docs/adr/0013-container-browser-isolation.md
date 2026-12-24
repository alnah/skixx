# 0013. Container browser isolation by default

## Status

Accepted. Amended by [0016](0016-host-browser-discovery.md).

## Context

Skixx renders untrusted pages. A host browser shares the user's profile, network,
and filesystem surface. Container isolation limits that exposure. It needs a
runtime and adds startup cost.

An automatic fallback to host mode would turn a missing runtime into a silent
security downgrade.

## Decision

Skixx runs browser commands in a container by default.

- `browser.isolation` accepts `container` and `host`. Container is the default.
- `browser.backend` accepts `auto`, `podman`, and `docker`. `auto` selects
  Podman on Linux and Docker on macOS and Windows.
- The egress proxy carries container traffic and applies
  `browser.network.allow_hosts` and `browser.network.allow_ports`.
- Skixx writes the embedded seccomp profile owner-only into each browser profile
  state directory. `browser.seccomp_profile` overrides it.
- Host mode needs `browser.bin` or `ROD_BROWSER_BIN`. Skixx never selects it
  automatically.
- When no container runtime is available, browser commands fail with
  `browser_isolation_unavailable` and the hint to set `browser.isolation=host`.
  Non-browser commands keep working.

## Consequences

- A container runtime is a prerequisite for browser commands.
- A missing runtime produces an error, not a silent host render.
- Host mode is an explicit, trusted fallback.
- Browser startup pays the container cost. Compare warm fetches when you measure
  navigation time.
- The proxy enforces container egress policy, outside page code.

## Alternatives considered

- Host browser by default: rejected, untrusted pages would share the user's
  environment.
- Automatic host fallback: rejected, it hides a security downgrade.
- Virtual machine per browser: rejected, heavier than needed for the current
  threat model.
