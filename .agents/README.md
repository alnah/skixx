# Agent skills

This folder holds versioned procedures for coding agents. Read the matching skill before the task, follow its checks, and report gaps against repository rules.

## Layout

```
.agents/
  README.md
  skills/
    project-plan/
      SKILL.md
    project-code/
      SKILL.md
    project-commit/
      SKILL.md
    project-docs/
      SKILL.md
    project-verify/
      SKILL.md
    project-deliver/
      SKILL.md
    project-text/
      SKILL.md
```

## Rules

1. One skill per task or decision.
2. State when to use the skill, the protocol, and the checks.
3. Link repository rules instead of copying them.
4. Version the skill with the repository and review it when the process changes.
5. Keep secrets, personal paths, and agent-specific settings out of skills.

## Protocol

- Context: read `AGENTS.md` and the documents named by the skill before editing.
- Sources: use `docs/agents/go-repos.md` and clone reference repositories into system temp per `docs/agents/ai-workflow.md`. Never clone reference repositories into the repository.
- Workflow: follow `docs/agents/ai-workflow.md` for planning, evidence, review, and handoff.
- Evidence: keep command output from `make check`, `make docs-check`, and the TDD gate when the skill requires it.

## Order

| Moment | Skill | Trigger |
| --- | --- | --- |
| Frame, design, plan | `project-plan` | New feature, specification, ADR, design trade-off, task plan |
| Implement with TDD | `project-code` | Approved plan, failing test, production change, refactor |
| Commit | `project-commit` | Checks pass and changes are ready to commit |
| Change documentation | `project-docs` | ADR, design document, README, specification, changelog, stale document |
| Test, debug, review | `project-verify` | Behaviour change, bug, coverage gap, fresh review |
| Refactor, measure, release | `project-deliver` | Cleanup, bottleneck, release, rollback, production check |
| Review text | `project-text` | Documentation pull request, large generated edit, text check |

`project-docs`, `project-commit`, and `project-text` are cross-cutting: use them when their trigger appears.
