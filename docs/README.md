# Documentation

This directory holds the public deep notes for Skixx. Start with the README;
these notes cover the details that would make it too long.

| Document | Purpose |
| --- | --- |
| [`spec.md`](spec.md) | Project goals, requirements, constraints, and acceptance criteria. |
| [`design/`](design/README.md) | Design rules for boundaries, types, dependencies, and side effects. |
| [`architecture/`](architecture/README.md) | Runtime components, boundaries, and main flows. |
| [`quality/testing.md`](quality/testing.md) | Test strategy, boundaries, commands, and evidence. |
| [`quality/tdd-gate.md`](quality/tdd-gate.md) | Local TDD phase gate, evidence, and review handoff. |
| [`agents/ai-workflow.md`](agents/ai-workflow.md) | Agent workflow, evidence, and reference repository protocol. |
| [`agents/go-repos.md`](agents/go-repos.md) | Go, external tool, and browser engine repositories, roles, and clone-first reading map. |
| [`agents/skill-evaluation.md`](agents/skill-evaluation.md) | Skill selection and outcome checks. |
| [`quality/review.md`](quality/review.md) | Review flow, checklist, and AI review rules. |
| [`browser.md`](browser.md) | Browser isolation, state, daemon, maintenance, troubleshooting. |
| [`benchmarks/browser-engines.json`](benchmarks/browser-engines.json) | Recorded browser engine benchmark baseline. |
| [`youtube-metadata.md`](youtube-metadata.md) | YouTube metadata provider contract and field mapping. |
| [`risks.md`](risks.md) | Threat model, risks, mitigations, and limits. |
| [`rollback.md`](rollback.md) | Restore an earlier release without losing state. |
| [`operations/postmortem.md`](operations/postmortem.md) | Incident template and postmortem triggers. |
| [`adr/`](adr/README.md) | Architectural decisions and their rationale. |
| [`CHANGELOG.md`](../CHANGELOG.md) | User-facing changes and release notes source of truth. |

Files matching `docs/_*.md` are local working notes ignored by Git. Durable
specifications, design rules, architecture, decisions, and operations belong
in tracked files listed above.

## Source of truth

Use generated references as the source of truth. Do not copy them here:

- `skixx schema` publishes the versioned CLI contract.
- `skixx help` publishes human-readable command help.
- `go doc` publishes the Go API.

A note here explains a reason, an operation, or an external contract. It must
not repeat a generated reference.

## Adding a note

Create a note only when three conditions hold:

1. You cannot derive the content from `skixx schema`, `skixx help`, or `go doc`.
2. The content stays stable across more than one release.
3. The content is too long for the README, roughly over 50 lines.

Update the table above in the same change. Keep private working notes in
`docs/_*.md`; they are ignored and do not replace tracked documentation.

## Style

These notes follow the plain-language principles of ISO 24495-1:2023:

- Write for one reader task per section.
- Use short sentences and active voice.
- Define a term at first use.
- Keep one term for one concept.
- Put the action before the warning.
- Prefer examples over abstractions.
