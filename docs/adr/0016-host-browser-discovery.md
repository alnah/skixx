# 0016. Host browser discovery

## Status

Accepted. Amends ADR 0013.

## Context

ADR 0013 states that host mode needs `browser.bin` or `ROD_BROWSER_BIN`. The
CLI resolves an empty browser path through browser discovery before it sends the
path to the daemon. `skixx browser session start` therefore starts an installed
Chrome or Chromium in host mode without an explicit path.

Host mode stays explicit. Only the browser path is optional.

## Decision

- `browser.isolation=host` stays explicit. Skixx never selects host mode.
- The host browser path resolves in this order: `browser.bin`, then
  `ROD_BROWSER_BIN`, then common install paths and `PATH`.
- An explicit path that does not exist fails before launch.
- Container mode ignores the host browser path.

## Consequences

- Host mode works with an installed Chrome or Chromium without extra config.
- The chosen host browser depends on the install paths of the machine.
- The host browser path clause of ADR 0013 is superseded by this record.
- `skixx tools check browser` and host launch use the same discovery path.

## Alternatives considered

- Require an explicit path always: rejected, browser discovery already exists
  and `skixx tools check` uses it.
- Remove discovery and keep the ADR 0013 text: rejected, this changes behavior
  outside a documentation correction.
