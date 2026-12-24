# Risks and limits

Scope: one local user. The daemon, browser, egress proxy, audit log, and state
files all run or live locally.

## Threat model

| Question | Answer |
|---|---|
| What is in scope? | CLI, local daemon, persistent browser, egress proxy, audit log, state files. |
| What can go wrong? | Unauthorized local access, browser escape, egress bypass, secret leakage, orphan processes, state corruption. |
| What mitigations exist? | Authenticated daemon socket, explicit browser modes, egress allowlist, redaction, process identity checks, lifecycle reaping. |
| Is the mitigation enough? | Reassess after each release and after every incident. |

## Risks

| Risk | Severity | Mitigation | Residual |
|---|---|---|---|
| Local user reads daemon token or state | Medium | Owner-only files and socket permissions | Same-user access remains possible |
| Browser process outlives daemon | High | Leakless guard, PID plus start-time identity, reaper | Kernel or guard failure |
| Container escape | High | Rootless Podman checks on Linux, Docker Desktop VM, read-only FS, seccomp, no runtime socket | Runtime vulnerability; explicit Docker Linux isolation is caller responsibility |
| Egress bypass | High | Proxy allowlist, redirect validation, private IP blocking, dial pinned to validated addresses | Runtime or resolver vulnerability |
| Secret in logs or errors | High | Environment-only credentials, URL/query redaction | Third-party tool output |
| State corruption after crash | Medium | Atomic writes, lifecycle version, backups | Manual restore needed |
| Process ID (PID) reuse kills an unrelated process | High | Verify start time and executable before kill | Clock granularity on some platforms |
| Page limit hides work | Low | Explicit `page_limit_reached`, close or reuse | Agent must handle the code |

## Limits

- Single user, no multi-tenant isolation.
- Container isolation is the default; host mode is an explicit weaker fallback.
  Host mode uses the local network without the egress proxy or its allowlists.
- Rootless mode is checked only for the Linux Podman backend. Explicit Docker
  on Linux is not checked; Docker Desktop isolates containers in a Linux VM on
  macOS and Windows.
- Process identity precision depends on the operating system.
- Metrics are process-local. They reset when the daemon restarts.
- Rollback does not migrate state forward. See `docs/rollback.md`.
