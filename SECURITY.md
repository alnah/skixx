# Security Policy

## Supported versions

Skixx is pre-1.0 software. Upgrade to the latest release when I publish a
security fix.

I do not backport security fixes to older v0 releases unless I say so explicitly
in a GitHub Security Advisory or release note.

## Reporting a vulnerability

Do not report security vulnerabilities through public GitHub issues,
discussions, or pull requests.

Use GitHub private vulnerability reporting for this repository. If GitHub does
not show private reporting, ask for a private contact path in a public issue.
Do not share sensitive details.

Include:

- affected version, tag, commit, or release asset;
- operating system and architecture;
- command, flags, config fields, and relevant environment variable names;
- external tool versions from `skixx tools check`, when relevant;
- steps to reproduce;
- expected and actual behavior;
- impact;
- proof of concept, if available;
- whether the issue affects providers, browser automation, downloads, external
  tools, config loading, output rendering, release artifacts, checksums, or CI
  workflows.

## Scope

Report issues such as:

- credential leakage in logs, JSON output, files, or error messages;
- arbitrary file overwrite, unsafe file permissions, or path traversal;
- unexpected local file read or local file exposure;
- command injection or unsafe external tool invocation;
- unsafe browser launch defaults, browser state exposure, or unintended browser
  profile sharing;
- download, capture, or transcription size-limit bypasses;
- unsafe handling of untrusted provider responses, feed data, PDFs, media files,
  or webpages;
- JSON output issues that can mislead downstream agents about command success,
  errors, provenance, or warnings;
- reachable dependency or Go standard library vulnerabilities;
- release artifact, checksum, tag, or GitHub Actions workflow compromise.

## Out of scope

I usually treat these reports as out of scope:

- provider outages, quota limits, billing behavior, or API policy changes;
- provider terms-of-service disputes;
- bugs in third-party services, APIs, browsers, websites, or external tools,
  unless Skixx invokes or handles them unsafely;
- malicious URLs, feeds, PDFs, media files, or webpages intentionally supplied by
  a user, unless Skixx violates its documented bounds or trust boundaries;
- content quality, legality, or rights disputes for third-party content;
- model or agent output quality when another system consumes Skixx JSON;
- vulnerabilities only present in unsupported Go versions or unsupported
  operating systems;
- reports that require already-compromised local credentials or arbitrary local
  code execution outside Skixx.

## User responsibilities

Skixx is a CLI for local use or trusted job runners. If you expose it through a
server, queue, bot, or agent platform, you are responsible for validating user
input, controlling filesystem paths, isolating browser state, protecting
credentials, and enforcing provider terms and quotas.

Do not put secrets in config files. Skixx reads credentials from the environment
only.

Use `ROD_NO_SANDBOX=1` only in trusted CI or container environments where Chrome
cannot start with its sandbox enabled.

## Leaked credentials

If a credential is exposed, treat it as compromised. Do not repeat the value in
an issue, pull request, commit, prompt, or log.

1. Revoke or rotate the credential with the provider or CI service.
2. Purge it from Git history, logs, release artifacts, and local evidence.
3. Restart the local daemon if its runtime token was exposed.
4. Review GitHub Actions runs for exposed tokens.
5. Open a private security advisory when the exposure affects users or
   releases.

## Disclosure

If I confirm a vulnerability, I will coordinate disclosure with the reporter,
prepare a fix, publish a release, and document the issue in a GitHub Security
Advisory when appropriate.
