# Contributing

Thanks for contributing to Skixx. This guide covers local setup, checks, and the
documentation rules.

## Requirements

- Go 1.27.5 or newer, matching `go.mod`.
- `make`.
- Chrome or Chromium for browser integration tests.
- Podman or Docker for container-mode browser development and image builds.
- Optional external tools for integration tests: `yt-dlp`, `ffmpeg`, `ffprobe`,
  `pdftotext`, `ocrmypdf`, `tesseract`, and Trafilatura. Run
  `skixx tools check` to inspect what is available.

## Setup

```sh
git clone https://github.com/alnah/skixx
cd skixx
go build ./...
make help
```

## Checks

Run the fast checks while working:

```sh
make quick
```

Before pushing, run the CI-equivalent checks:

```sh
make check
```

Browser integration tests need a browser. They are part of the full suite:

```sh
make ci
```

Individual targets:

```sh
make fmt              # format Go files and imports
make fmt-check        # check formatting
make fix              # apply Go modernizer fixes
make fix-check        # check pending modernizer fixes
make docs-check       # Markdown text and documentation drift
make lint             # golangci-lint
make vet              # go vet
make test             # unit tests
make test-race        # race tests
make cover            # coverage profile, summary, and >90% gate
make test-browser     # browser-tag integration tests
make cover-browser    # browser-tag coverage
make govulncheck      # reachable vulnerabilities
make goreleaser-check # validate release config
```

CI runs the browser job with `ROD_NO_SANDBOX=1` on GitHub Actions, because the
hosted Linux runner cannot use Chrome's sandbox in this setup. Do not copy that
setting to a local machine.

`make check` runs a pinned GoReleaser through `go run`, so no separate binary
install is required. Set `GORELEASER=/path/to/goreleaser` to test a local build.
`make cover` fails when overall statement coverage is not strictly above 90%.

## Style

- Format with `gofmt` and `goimports -local github.com/alnah/skixx`.
- Prefer standard library and explicit errors.
- Wrap errors with context and `%w`.
- Pass `context.Context` as the first parameter.
- Keep files near 500 lines; split by responsibility.
- Name files after what they define, not after the module.
- Write short, behavior-driven doc comments for exported symbols.
- Write comments for the reason and constraints. Delete commented-out code and
  redundant comments.

## Tests

Follow [docs/quality/testing.md](docs/quality/testing.md) for strategy,
boundaries, edge cases, fixtures, race checks, coverage, and evidence.

- Assert observable behavior and stable contracts, not private structure.
- Cover happy paths, failure paths, boundaries, and error propagation.
- Use the race detector for concurrency changes.
- Keep coverage meaningful in `internal/...`; keep `cmd/...` thin.
- Add a regression test with every bug fix.

## AI-assisted contributions

AI tools may help write code, tests, and documentation. The human contributor
remains responsible for the full change, must understand it, and must be able
to explain and revise it during review.

- Disclose AI assistance in the pull request description: name the tool and
  describe what it helped with. Add an `Assisted-by: <tool> <version>` trailer
  when AI wrote substantial code, tests, or documentation.
- Do not submit bulk, queue-driven, or fully autonomous agent contributions.
  The human submitter opens the pull request and answers review questions.
- Write issues, pull request descriptions, and comments in your own words.
  Do not paste generated prose or automated summaries.
- Do not modify, delete, or weaken existing tests, fixtures, or documented
  invariants to make a change pass. Explain any intentional behavior change
  in the pull request.
- Bug fixes need a regression test that fails for the bug before production
  code changes.
- Keep pull requests small and focused.

## Agent workflow

Contributors using coding agents follow `.agents/README.md` and
[docs/agents/ai-workflow.md](docs/agents/ai-workflow.md). Read the matching
skill before the task and keep evidence from its checks.

## Review

Follow [docs/quality/review.md](docs/quality/review.md). Open a small pull
request with goal, changes, evidence, risks, and rollback path. A human reviews
and merges after the checks pass. Maintainer approval is required for
dependency manifests, CI workflows, tests, fixtures, and public contract
documents.

## Documentation

The README is the entry point, not the reference.

- Use generated references as the source of truth: `skixx schema`, `skixx help`,
  and `go doc`. Do not copy them into Markdown.
- Add a note under `docs/` only when three conditions hold: you cannot derive the
  content from a generated reference; it stays stable across releases; it is too
  long for the README.
- Update `docs/README.md` when adding a note.
- Keep `docs/spec.md`, `docs/design/README.md`, and `docs/architecture/README.md`
  current when goals, design rules, or components change.
- Record architectural decisions under `docs/adr/`, one decision per record.
- Add user-facing changes under `## [Unreleased]` in `CHANGELOG.md`.
- Update docs in the same change as the code.
- Write in plain language: short sentences, active voice, one term per concept.
- Check links and command examples before opening a pull request.

## Commits and releases

Use clear commit prefixes such as `feat:`, `fix:`, `refactor:`, `test:`, `docs:`,
`ci:`, `chore:`, and `build:`. GoReleaser fallback notes exclude low-signal
prefixes; published release notes come from `CHANGELOG.md`.

Releases use `v0.Y.Z` tags. `go run ./scripts/ensure-v0-release-tag` validates each
tag. Release procedure:

1. Rename `## [Unreleased]` in `CHANGELOG.md` to `## [0.Y.Z] - YYYY-MM-DD`.
2. Commit the changelog and confirm CI passes.
3. Tag `v0.Y.Z` and push the tag.
4. The release workflow extracts the section with `go run ./scripts/release-notes`
   and GoReleaser publishes the release notes with the assets.
5. Add an empty `## [Unreleased]` back on the default branch after publication.

The public interface is unstable until v1.0.0.

## Security

Report vulnerabilities privately. See [SECURITY.md](SECURITY.md). Do not open
a public issue for a security problem.

## Dependencies

Ask a maintainer to approve a new direct dependency or build tool before you
open the pull request. State the need, why the standard library or a local
implementation is insufficient, and the maintenance and license impact.

- Check maintenance activity, size, license compatibility with Apache-2.0, and
  known vulnerabilities. `make license-check` checks compiled runtime
  packages.
- Update `go.mod` and `go.sum` in the same pull request.
- Renovate proposes scheduled updates; the approval and check rules still
  apply.
- Remove a dependency when the project no longer needs it.

## License

Skixx uses the Apache License 2.0. When you contribute, you agree that your
contribution uses the same license. See [LICENSE](LICENSE) and
[NOTICE](NOTICE).
