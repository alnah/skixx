---
name: commit-changes
description: Prepare and create small atomic commits. Use when checks pass and changes are ready to commit, or before syncing commits with the remote.
---

# Commit changes

## When to use

- The user asks to commit changes.
- A change passes its checks and belongs in version control.
- A commit needs splitting, recovery, or a clear message.

Do not commit failing checks, generated evidence, secrets, or unrelated edits.

## Protocol

1. Read `AGENTS.md` and the matching skill for the work.
2. Run `make check`. If format or fix checks fail, run `make fmt` or `make fix`, then rerun. Run `make ci` when browser paths change. Do not stage until checks pass. For focused checks, use `verify-change`.
3. Inspect state before staging:
   - `git status`
   - `git diff`
   - `git diff --cached`
   - `git --no-pager log --pretty=format:'%h %s (%cr) <%an>' -n 50`
4. Split unrelated changes into small atomic commits. Keep one intention per commit.
5. Stage explicit paths. Do not commit `.env`, `.env.*`, `.tdd/`, `coverage.out`, `coverage-browser.out`, binaries, or private notes. Keep `.env.example` when it contains names only.
6. Check the staged diff with `git diff --cached` and `git diff --cached --check`.
7. Write the commit:
   - Subject: imperative, informative, 50 characters or fewer.
   - Type: `feat`, `fix`, `refactor`, `build`, `ci`, `chore`, `docs`, `style`, `perf`, or `test`.
   - Scope: never use a scope.
   - Body: blank line, then why and constraints, wrapped near 72 characters.
   - Footers: `BREAKING CHANGE:` and trailer-style footers when needed.
8. Commit on the current branch unless the user asks for a new branch.
9. Do not push, rebase, or merge unless the user asks. Use `git fetch` before sync decisions. Use `--force-with-lease` for a needed rewrite and never plain `--force`.
10. Report the commit hash and working tree state.

## Checks

- [ ] `make check` passes, and `make ci` passes when browser paths change.
- [ ] Commit is atomic and subject is within 50 characters.
- [ ] No scope in the subject.
- [ ] Body explains why when the change is not obvious.
- [ ] No secret, credential, evidence, or generated artifact is staged.
- [ ] Working tree state is reported.
