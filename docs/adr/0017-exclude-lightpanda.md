# 0017. Exclude Lightpanda from browser engines

## Status

Accepted.

## Context

Lightpanda is a lightweight headless browser written in Zig. It offers CDP,
WebDriver BiDi, fetch dumps, cookies, proxy support, and network interception.
It also carries constraints that do not fit Skixx:

- The license is AGPL-3.0-only.
- Telemetry is enabled by default and requires an environment variable to
  disable.
- The `serve` endpoint has no authentication in the upstream container setup.
- `sharedbrowser` is experimental and closes guest connections when the first
  connection ends.
- Layout support is still improving. PDF output is text-only.

Skixx is Apache-2.0 and publishes binaries and container images. Bundling
Lightpanda in an official release or image creates AGPL distribution duties:
license notices, corresponding source, build inputs, and source offers for
network use when the engine is modified. Skixx wants Moli as the default engine,
Obscura for stealth, and Chrome for compatibility. Lightpanda adds a fourth
adapter, a fourth image, tests, and support work for a capability set already
covered.

## Decision

- Skixx does not integrate Lightpanda as a browser engine.
- Skixx does not ship Lightpanda binaries, container images, or build scripts.
- Skixx does not list Lightpanda as a supported engine or reference repository.
- Skixx does not add a Lightpanda adapter, capability entry, test path, or CI
  job.
- The browser engine set is Moli, Obscura, and Chrome.

## Consequences

- No AGPL distribution obligation reaches Skixx releases or images.
- No Lightpanda telemetry or unauthenticated CDP endpoint needs handling.
- Less adapter code, less image surface, and fewer contract tests.
- Users who want Lightpanda can still call it outside Skixx. Skixx adds no
  support contract for that path.

## Alternatives considered

- Bundle Lightpanda and provide AGPL compliance files: rejected. It adds legal
  review, source distribution, and release maintenance for no unique capability.
- Support an optional user-provided Lightpanda binary: rejected. It still needs
  adapter code, tests, docs, and error handling. The benefit over Moli and
  Obscura is too small.
- Keep Lightpanda in the reference repository map: rejected. The map is a list
  of tools Skixx uses or evaluates. Listing it implies a future integration.
