# Code review

A review checks a change before it reaches the main branch. It focuses on
correctness, security, comprehension, and maintainability. Automated gates
handle formatting, lint, types, and mechanical checks.

## Flow

1. The author opens a small pull request with goal, changes, evidence, risks,
   and rollback path. Use `.github/pull_request_template.md`.
2. CI runs the project gates.
3. A reviewer reads the diff, the linked specification or ADR, and the
   verification output.
4. The reviewer reports findings or approves. The author updates the change
   and supplies new evidence when needed.
5. A human merges after the checks pass.

## Reviewer checklist

- Does the change meet its goal and acceptance criteria?
- Do tests cover the new behaviour, failure paths, and edge cases?
- Do new tests use an external `_test` package and the public boundary unless
  an internal unit is justified?
- Do new tests avoid dead assertions, branch padding, and broad nolint
  comments?
- Does the evidence match the commands that produced it?
- Does the change expose secrets, unsafe input handling, permission gaps, or
  new dependencies?
- Does the change preserve the JSON contract, warning codes, error codes, exit
  codes, and schema/help surfaces?
- Does the design fit the architecture, design rules, and ADRs?
- Are specification, design, architecture, ADR, changelog, and diagram updates
  included when required?
- Is the diff small enough to review with care?
- Is the rollback path clear when the change affects releases, state, or
  external tools?

The reviewer does not repeat work that a tool can do. Formatting, lint rules,
and type errors belong to the gates.

## Review with AI assistance

An agent can review a diff, but it must work from a fresh context. Give the
reviewer the diff, specification, evidence, and repository rules. Do not give
it the author's chat history.

```text
Review this diff against the specification and repository rules.
Report correctness, security, contract, and missing-test problems.
Skip style comments that linters already cover.
For each finding, cite the file and line.
Do not approve the change.
```

Keep findings that affect correctness, security, or maintenance. Do not add
abstractions to satisfy a reviewer that must produce findings.

## Limits

- AI review is an extra check, not the only review.
- A human remains responsible for the merge decision.
- If the change needs a new design decision, stop and write a design document
  or ADR before review continues.
