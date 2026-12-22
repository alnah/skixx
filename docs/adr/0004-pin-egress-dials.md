# 0004. Pin egress dials to validated addresses

## Status

Accepted.

## Context

Skixx fetches untrusted URLs through plain HTTP downloads, metadata probes, and
podcast feeds. The egress policy validates schemes, ports, host allowlists, and
resolved addresses before a request.

A separate DNS lookup at dial time leaves a rebinding window: the first lookup
can pass the policy and the second can target loopback, a private address, or
the local network. A proxy or custom transport resolves destinations outside
the policy check and reopens the same window.

## Decision

Guarded HTTP clients pin every dial to the addresses validated by the egress
policy.

- The validated dialer resolves through `Policy.ResolveHost` immediately before
  connecting and dials only the returned addresses.
- Proxying, including `HTTP_PROXY`, `HTTPS_PROXY`, and custom proxy resolvers,
  stays disabled because a proxy resolves the destination outside the policy.
- Custom TLS dialers stay disabled for the same reason.
- A guarded client rejects a base transport that cannot be pinned and returns
  `ErrUnpinnedTransport`.
- `TestPolicy` keeps deterministic fake transports usable in test fixtures. It
  is never valid for production configuration.

## Consequences

- DNS rebinding cannot redirect a guarded dial to a blocked address.
- Users behind a mandatory HTTP proxy cannot use the guarded HTTP paths. Skixx
  currently exposes no proxy configuration for these paths.
- Callers cannot inject an arbitrary HTTP transport into a guarded client.
- Tests that need fake transports must use `TestPolicy`.
- The egress policy remains the single owner of destination validation.

## Alternatives considered

- Keep environment proxy support: rejected, the proxy resolves destinations
  outside the policy and bypasses private address checks.
- Validate the proxy destination in the policy: rejected for now, it adds a
  proxy contract and a new trust boundary without a current requirement.
- Trust custom transports after URL validation: rejected, DNS resolution inside
  the transport defeats the policy.
- Host allowlist only: rejected, it does not stop DNS rebinding to a blocked
  address for an allowed host.
