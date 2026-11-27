---
name: feature-review
description: Reviews one spec's worktree with exactly two agents — code-reviewer writes findings, code-fixer fixes those with an owner — then the lead confirms with the repo checks. Writes reviews/Sxx-review.md. Use after feature-execute.
argument-hint: "<feature folder> <spec id>"
---

# feature-review: reviewer, then fixer

**Works in:** the spec's worktree
**Reads:** the spec, the manifest, `git diff feature/<NNN>-<slug>...HEAD`
**Writes (owns):** `reviews/Sxx-review.md`

## Steps
1. **Review.** Launch `code-reviewer` with the diff base `feature/<NNN>-<slug>` and the spec path.
   It also checks: changed-line coverage of at least 80% (`go test -coverprofile`), that every manifest row passes,
   and that each new test would fail without the change. To check that, revert the production change mentally or on a scratch branch.
2. **Fix.** Launch `code-fixer` with the findings that have `owner: fixer`. Findings with `owner: human` are listed for the human.
3. **Confirm.** You, the lead, run `make verify` yourself and compare the results with what the fixer reported.
4. Write `reviews/Sxx-review.md`:
   ```
   ## Findings    (the reviewer's table, plus a status column: fixed / disputed / open)
   ## Checks      (each one passed / failed / not run, from YOUR run)
   ## Verdict     ready | not ready (why)
   ```
5. If the verdict is "ready", commit any fixes: `fix(Sxx): review findings`.
   Then **ask the human** whether to merge the spec branch into `feature/<NNN>-<slug>`.

## Rules
- Ready means 0 blockers and 0 majors open, and `make verify` green.
- Exactly two sub-agents per round, and at most 2 rounds. After that, report what is still open.

**Next:** `verify` (already included above), then `feature-insight`
