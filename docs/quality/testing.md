# Testing

Tests are the deterministic gate for Skixx behaviour. They protect the public
CLI contract, provider boundaries, filesystem permissions, state writes, and
concurrency paths. Write or update tests with each behaviour change.

## Strategy

- Assert observable behaviour and stable contracts. Avoid coupling to private
  structure, call order, or incidental formatting.
- Prefer external test packages (`package foo_test`) for new tests. Use the
  package under test through its exported API, CLI, daemon protocol, or fixture
  boundary.
- Keep a same-package test only for a complex unexported parser, security
  check, or lifecycle unit that has no public seam. Document the reason in the
  test file or its entry in `testdata/internal-test-allowlist.txt`, and keep it
  focused on behaviour, not branch padding.
- The allowlist is an explicit file ledger, not a count budget. Do not add
  entries; remove an entry when its test moves to an external `_test` package.
  The policy test rejects new same-package files, stale or duplicate entries,
  and entries without a reason.
- Do not test a private helper that only wraps exported behaviour. Exercise the
  exported command or client path instead.
- Do not add dead assertions, test-local reimplementations of production logic,
  or file-level `//nolint:lll`. Split tests instead of adding
  `//nolint:gocyclo` to a test function.
- Cover happy paths, failure paths, boundaries, error propagation, cleanup,
  and concurrency where relevant.
- Keep most tests small and deterministic. Use browser-tag and integration
  tests only for paths that need a real browser or local tool.
- Add a regression test with every bug fix.
- Do not change, delete, or weaken an existing test, fixture, or documented
  invariant just to make a change pass. Explain an intentional behavior
  change in the pull request.
- Keep invariant and contract tests explicit. A bug fix starts with a test that
  fails for the bug and passes after the fix.
- Do not add `t.Skip`, coverage exclusions, or suppression comments without a
  reason and maintainer approval.

## Text checks

`make docs-check` runs `go run ./scripts/check-text` on tracked and non-ignored
Markdown files. It enforces plain typography and a conservative set of prose
patterns: stretched vocabulary, inflated importance, superficial analysis,
promotional tone, rigid conclusions, vague attribution, chat leftovers, and
negative parallelism. Fenced code blocks are skipped for prose checks so
examples and command output stay untouched. Common technical words stay
allowed and the rule list rejects only distinctive patterns.

## Commands

```sh
go test ./...                         # unit and package tests
go test -race ./...                   # race detector
go test -tags browser ./internal/...  # browser integration tests
make quick                            # format check, lint, tests, build
make check                            # CI-equivalent local checks
make docs-check                       # Markdown text and documentation drift
make cover                            # coverage profile, summary, and >90% gate
```

See [CONTRIBUTING.md](../../CONTRIBUTING.md) for the full target list and
environment requirements.

## Boundaries and edge cases

Test inputs at the edge of the system: CLI flags, JSON config, provider
responses, feeds, webpages, PDFs, media metadata, and daemon calls. Include
these cases when they apply:

- `0`, `1`, and `N` values
- empty and malformed input
- unsupported fields, schemes, methods, and enum values
- timeout, retry, and cancellation
- oversized bodies, text budgets, and page limits
- duplicate or out-of-order events
- owner-only file modes and leader-only cleanup

## Fakes and fixtures

Prefer small in-memory fakes or real fixtures over call-recording mocks. Keep
test data under `testdata/` when it represents an external format or contract.
Use fakes for clocks, sleepers, resolvers, container runtimes, browsers, and
approval prompts when the real dependency is slow or non-deterministic.

For network paths, use `httptest` and explicit egress test policies. Do not
weaken production egress checks to make a fixture pass.

## Concurrency and resources

- Run `go test -race ./...` for concurrent changes.
- Assert goroutine, process, browser, container, and file cleanup.
- Avoid sleeps. Use channels, contexts, and bounded timeouts.
- Keep cancellation paths explicit: a canceled context must stop work and
  release owned resources.

## Coverage and benchmarks

Coverage finds untested paths. It does not prove that assertions are useful.
Keep meaningful coverage in `internal/...`; keep `cmd/...` thin and test its
wiring, flags, startup, shutdown, and error paths. `make cover` fails when
overall statement coverage is not strictly above 90%; the check uses exact
statement counts, not the rounded summary. Codecov reports diff and trend
signals; inspect uncovered changed lines before merge.

Use the scripts under `scripts/` for local benchmarks. Paid provider
benchmarks are smoke checks and never run in CI. For Go performance work,
capture a baseline with `go test -bench` or `pprof` before changing the code,
then compare the same command and workload.

## Evidence

Put the command and relevant output in the pull request. A statement that tests
pass is not evidence. A failing check must be fixed or disabled with a linked
issue and a plan to restore it.
