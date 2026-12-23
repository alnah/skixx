---
name: deliver-change
description: Refactor, measure, release, and check production behavior. Use when cleaning code, optimizing a bottleneck, preparing a release, or planning rollback and postmortem work.
---

# Deliver change

## When to use

- Code needs cleanup without a behaviour change.
- A bottleneck needs a measured fix.
- A release needs validation, notes, or rollback.
- Production health or an incident needs a review.

## Protocol

1. Read `AGENTS.md`, `docs/quality/tdd-gate.md`, `docs/rollback.md`, and `CONTRIBUTING.md` release procedure when relevant.
2. Refactor in small steps. Keep refactors separate from behaviour changes and follow `implement-change`.
3. Inspect refactors for removed edge cases or changed behavior. Run `make quick` after each step.
4. Measure before changing performance. Record the number, command, hardware, and dataset.
5. Fix the bottleneck at the right level: algorithm, data layout, batching, streaming, caching, or network call.
6. Re-measure and keep before and after numbers in the pull request.
7. For a release:
   - Confirm `make check` and `make ci` pass.
   - Update `CHANGELOG.md` and release notes per `CONTRIBUTING.md`.
   - Validate the tag with `go run ./scripts/ensure-v0-release-tag`.
   - Extract notes with `go run ./scripts/release-notes`.
   - Confirm the rollback path before publishing.
8. Record incidents in a blameless postmortem using `docs/operations/postmortem.md` and add a regression test.
9. Clean up temporary files, local evidence, and reference repositories. Do not commit `.tdd/`.

## Checks

- [ ] Refactor stays separate from behaviour change.
- [ ] `make check` passes after each step.
- [ ] Measurements include before and after values and method.
- [ ] Release notes, tag validation, and rollback path are checked.
- [ ] Incident follow-up has a regression test and owner.
- [ ] No temporary artifact or secret is staged.
