---
name: project-docs
description: Write and audit specifications, ADRs, README files, changelogs, and document drift. Use when a change affects a public contract, a durable decision, user-visible behaviour, or a document that may no longer match the code.
---

# Project docs

## When to use

- A choice is expensive to reverse.
- A public API or user-visible behaviour changes.
- A feature needs a specification or design note.
- Two documents disagree or a document describes old code.

Do not add a note for obvious code, commented-out code, or a throwaway prototype.

## Protocol

1. Read `AGENTS.md`, `docs/README.md`, and the convention of the target folder before writing.
2. Choose the record type:
   - Expensive-to-reverse choice: ADR in `docs/adr/`, following `docs/adr/README.md`.
   - Trade-offs before code: design note in `docs/design/README.md`.
   - Feature behaviour: `docs/spec.md` or the relevant public contract.
   - User-visible change: an entry under `## [Unreleased]` in `CHANGELOG.md`.
   - Test or workflow rule: `docs/quality/testing.md`, `docs/quality/tdd-gate.md`, or `docs/agents/ai-workflow.md`.
3. Write context, decision or proposal, alternatives, and consequences. Mark unknowns as open questions.
4. Update the documents that the change makes stale: README, architecture, design, ADR index, `docs/README.md` table, or `scripts/doc-drift-pairs.txt`.
5. Check evidence:
   - `go run ./scripts/check-doc-drift <code_path> <doc_path>`
   - `go run ./scripts/check-text`
   - `make docs-check`
   Report `can't tell` as uncertain, never as current.
6. Append changelog entries. Do not rewrite past entries.
7. Apply `AGENTS.md` principles and the style in `docs/README.md`.

## Rules

- Document why the code exists.
- One ADR per decision. Do not rewrite an old decision; write a new one and mark the old one superseded.
- Keep design notes short. List options and costs.
- Use one term for one concept.
- Do not claim that a document is current when history cannot prove it.
- Keep generated references in `skixx schema`, `skixx help`, and `go doc`; do not copy them into Markdown.

## Checks

- [ ] Target folder and format match existing conventions.
- [ ] Expensive decisions have an ADR.
- [ ] `docs/README.md` lists new notes.
- [ ] `CHANGELOG.md` has a user-facing entry when needed.
- [ ] Drift check reports current or uncertain, not stale.
- [ ] `make docs-check` passes.
- [ ] No secret, personal path, or unsupported claim is present.
