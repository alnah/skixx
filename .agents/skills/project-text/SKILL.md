---
name: project-text
description: Review repository text for plain language and the Markdown text contract. Use before a documentation pull request or after a large generated edit.
---

# Project text

## When to use

- Before opening a documentation pull request.
- After a large generated or edited Markdown change.
- When `make docs-check` reports a text finding.

## Protocol

1. Run `go run ./scripts/check-text`.
2. Check the document against the plain-language style in `docs/README.md`: one reader task per section, short sentences, active voice, one term per concept, action before warning.
3. Check typography:
   - Straight apostrophe `'`.
   - Three dots `...`.
   - No em dash.
   - No curly quotes or apostrophes.
   - Sentence case headings, except proper nouns, acronyms, product names, and the first word after a colon.
4. Check prose patterns rejected by `check-text`:
   - Stretched vocabulary and inflated importance.
   - Superficial analysis and promotional tone.
   - Rigid conclusions and vague attribution.
   - Chat leftovers and negative parallelism.
5. Keep fenced code blocks untouched for prose rules; examples and command output keep their exact content.
6. Replace a vague claim with a fact, link, or remove it. Do not weaken check rules to fit text.
7. Keep the edit small. Preserve correct text and existing terminology.
8. Run `go run ./scripts/check-text` and `make docs-check` again.

## Checks

- [ ] `go run ./scripts/check-text` passes.
- [ ] `make docs-check` passes.
- [ ] Typography rules are satisfied.
- [ ] No empty summary, conclusion, or vague attribution remains.
- [ ] Commands, paths, and links remain valid.
- [ ] Fenced examples are intact.
