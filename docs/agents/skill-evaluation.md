# Skill evaluation

Check that Pi selects the right skill from its name and description, and that the skill changes the agent action on a real task. Run this evaluation when a skill name, description, or workflow changes.

## Selection check

Start a fresh Pi session for each prompt. Do not name the skill in the prompt. Record the skill Pi selects, or `none`.

| Skill | Should select | Should skip |
| --- | --- | --- |
| `plan-change` | Plan the retry flag change. Write an ADR for the cache layout. Split this spec into vertical slices. | Fix the failing fetch test. Run `make check`. Rewrite this README section. |
| `implement-change` | Implement the approved retry plan with TDD. Write a failing test for this bug, then fix it. Refactor these functions without changing behavior. | Review this pull request. Draft the commit message. Document the new option. |
| `verify-change` | Check coverage and race behavior. Debug the flaky browser test and prepare a fresh review. Review this diff against the plan. | Implement the approved plan. Split this diff into commits. Plan the config migration. |
| `commit-changes` | Create one atomic commit for these passing changes. Split these unrelated edits into commits. Check the staged diff, then commit. | Run the tests and fix the failure. Plan this feature before coding. Review this paragraph. |
| `write-docs` | Update the ADR and CHANGELOG for this contract change. Write a design note on the provider boundary. This README no longer matches the code. | Implement the retry flag. Run `make docs-check`. Commit the documentation changes. |
| `deliver-change` | Measure the PDF extraction bottleneck before and after. Prepare release notes, tag check, and rollback path. Write the incident postmortem. | Implement the approved plan. Review this pull request. Plan this refactor. |
| `review-text` | Review this Markdown page for plain language and typography. `make docs-check` failed; find the text finding. Check this generated documentation edit. | Write the design note for the new boundary. Commit the documentation changes. Plan the README restructure. |

Pass rule: the expected skill wins for every prompt in its row, and near misses select another skill or `none`.

## Outcome check

Pick one real task per skill. Run it once with the skill and once without it in a fresh session. Record:

- selected skill and loaded files
- required commands or paths the agent executed
- checks, test results, and final diff
- input and output tokens, duration, and review findings

One run is a signal, not proof. Repeat when the result decides a skill change.

## Response to a failure

- Selection failure: change the name or description first. Add trigger words that match the task.
- Action failure: add one concrete command, path, or stop condition. Remove instructions the model already follows.
- Cost failure: shorten the body and move rare detail to a reference file.
- Record the result in the pull request when a skill changes.
