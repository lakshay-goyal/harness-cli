---
name: feature-execute
description: Makes the spec's red tests green by writing production code only, in test-row order, copying the shape of the reference example, validating after every row, until all owned tests pass and repo checks are clean — or a blocker is written down with evidence. Use after feature-tdd.
argument-hint: "<feature folder> <spec id>"
---

# feature-execute: make them green

**Works in:** the spec's worktree
**Reads:** the spec (sections 4 and 5), the manifest `specs/Sxx-<slug>.tests.md`, `06-context.md` (reference examples)
**Writes:** production code only

## Loop (one manifest row at a time, in order)
1. Write the smallest production change that makes this row green. Follow spec section 5's build order, and
   **copy the shape of the file named in the "copies" column**.
2. Validate after every row:
   ```bash
   go build ./... && go vet ./... && make fmt-check
   go test ./tests/internal/<package>/...
   ```
3. Mark the row green in your working notes. Don't edit the manifest.

## Stop conditions
| Situation | What to do |
|---|---|
| A test contradicts the spec | **Dispute**: build what the spec says, leave the test red, and record both in `decisions.md` |
| The same test fails 3 runs in a row on the same line with no new idea | **Stall**: stop and write a blocker with the output |
| You need a file outside spec section 5 | Stop, record it, and ask. No scope creep. |

## Finish
1. Run `make verify`. Record each check as passed / failed / not run.
2. Run the guard: `.claude/scripts/check_changed_paths.sh production-only <last commit of feature-tdd>`.
   Revert any change to tests.
3. Wire the new pieces in `internal/app/app.go` and `internal/cli/root_command.go` if the spec says so.
4. Commit on the spec branch: `feat(Sxx): <spec title>`.
5. Append to `progress.md`: green rows, red rows with reasons, check results.

## Rules
- Production code only. Follow `.claude/rules/simple-code.md` strictly, especially "Features read like a story":
  one feature function per user action, checks as one-line calls to their homes, and a feature's service code in
  `<domain>_service.go` + `<domain>_service_guards.go` even when section 5 lists more files (fewer files is allowed;
  keep every section 4 name and signature).
- Never weaken, skip or delete a test to get to green.

**Next:** `feature-review`
