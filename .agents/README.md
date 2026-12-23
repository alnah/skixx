# Agent skills

This folder holds versioned procedures for coding agents. Read the matching skill before the task, follow its checks, and report gaps against repository rules.

## Layout

```
.agents/
  README.md
  skills/
    plan-change/
      SKILL.md
    implement-change/
      SKILL.md
    commit-changes/
      SKILL.md
    write-docs/
      SKILL.md
    verify-change/
      SKILL.md
    deliver-change/
      SKILL.md
    review-text/
      SKILL.md
```

## Rules

1. One skill per task or decision.
2. State when to use the skill, the protocol, and the checks.
3. Link repository rules instead of copying them.
4. Version the skill with the repository and review it when the process changes.
5. Keep secrets, personal paths, and agent-specific settings out of skills.
6. Keep each description to what the skill does and when to use it.
7. Update this catalog when a skill name or trigger changes.

## Protocol

- Context: read `AGENTS.md` and the documents named by the skill before editing.
- Sources: use `docs/agents/go-repos.md` and clone reference repositories into system temp per `docs/agents/ai-workflow.md`. Never clone reference repositories into the repository.
- Workflow: follow `docs/agents/ai-workflow.md` for planning, evidence, review, and handoff.
- Evidence: keep command output from `make check`, `make docs-check`, and the TDD gate when the skill requires it.
- Evaluation: follow `docs/agents/skill-evaluation.md` after a trigger, name, or workflow change.

## Order

| Moment | Skill | Trigger |
| --- | --- | --- |
| Frame, design, plan | `plan-change` | New feature, specification, ADR, design trade-off, task plan |
| Implement with TDD | `implement-change` | Approved plan, failing test, production change, refactor |
| Commit | `commit-changes` | Checks pass and changes are ready to commit |
| Change documentation | `write-docs` | ADR, design document, README, specification, changelog, stale document |
| Test, debug, review | `verify-change` | Behaviour change, bug, coverage gap, fresh review |
| Refactor, measure, release | `deliver-change` | Cleanup, bottleneck, release, rollback, production check |
| Review text | `review-text` | Documentation pull request, large generated edit, text check |

`write-docs`, `commit-changes`, and `review-text` are cross-cutting: use them when their trigger appears.
