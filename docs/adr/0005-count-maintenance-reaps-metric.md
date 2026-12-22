# 0005. Count successful maintenance runs in the reaps metric

## Status

Accepted.

## Context

Daemon health exposes process-local session counters, including `reaps`. The
docs only stated that metrics reset on daemon restart, so the counter had no
precise contract.

The implementation drifted from the intended maintenance scope: `browser.prune`
incremented `reaps` twice, `browser.reap` never incremented it, and dry runs
were counted even though they mutate nothing. Automatic daemon lifecycle passes
also have no separate counter.

## Decision

`reaps` counts successful manual maintenance daemon commands.

- Increment once after a successful non-dry `browser.prune` command.
- Increment once after a successful non-dry `browser.reap` command.
- Do not increment for dry runs, failed commands, or automatic daemon lifecycle
  passes.
- Use one shared metrics helper for the increment predicate so both maintenance
  handlers keep the same contract.
- Document the counter contract in `docs/browser.md`.

## Consequences

- Daemon health reports one `reaps` increment per successful maintenance action.
- Operators and tests can distinguish real maintenance runs from dry-run probes.
- Automatic lifecycle pass volume stays outside this counter. A separate
  automatic-reaper counter can be added later if that visibility is needed.
- The JSON field name and health payload stay unchanged.
- The counter remains process-local and resets when the daemon restarts.

## Alternatives considered

- Count every maintenance command, including dry runs: rejected, dry runs make
  no maintenance change and would inflate the metric.
- Count automatic daemon lifecycle passes too: rejected, they are periodic
  background work, not manual commands, and would mix two different rates.
- Remove the `reaps` field: rejected, it would break the daemon health JSON
  contract without need.
- Add separate `prunes` and `reaps` counters: rejected, the existing field and
  maintenance surface treat both commands as one maintenance class.
