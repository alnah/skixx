# 0012. Opt-in HTTP response cache

## Status

Accepted.

## Context

Skixx keeps no provider response cache and no database, to respect content
creators and providers. Some workflows still fetch the same plain HTTP page
repeatedly, and a cache would avoid redundant network work.

If Skixx enabled a cache by default, staleness would stay hidden and behavior
would change between runs. A provider-level cache would also keep third-party
responses longer than the user intends.

## Decision

Skixx caches HTTP responses only when you pass `--cache-dir DIR`.

- Skixx keys entries by URL and writes them with owner-only permissions.
- Skixx reuses cached entries until you remove the directory. It never
  revalidates or expires entries.
- If a cached body is larger than the request byte limit, Skixx treats it as a
  miss. The cache never bypasses a bound.
- With a cache, each plain HTTP item reports `metadata.cache` as `hit` or
  `miss`.
- `--no-cache` turns caching off and excludes `--cache-dir`.
- The cache applies to plain HTTP fetches only. `--render` always uses the
  browser.
- Skixx never caches provider API responses.

## Consequences

- Default runs stay fresh and stateless.
- You decide when stale data is acceptable; remove the directory to refresh.
- The cache is plain files. You can inspect or delete them without a database.
- Do not pass `--cache-dir` when you need fresh data.
- The request byte limit bounds the cache, not a separate quota.

## Alternatives considered

- Cache on by default: rejected, hidden staleness and surprising disk use.
- ETag or Last-Modified revalidation: rejected for now, it adds network calls
  and provider-specific behavior to a simple file cache.
- Provider response cache: rejected, it conflicts with the no-cache principle
  and creator rights.
