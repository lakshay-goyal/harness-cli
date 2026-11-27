---
name: feature-tdd
description: Writes every row of a spec's test plan as RED tests, using three agents in sequence (edge-case-finder → verify into plan → test-writer), plus the test manifest Sxx-<slug>.tests.md. Only test paths change. Use after feature-worktree.
argument-hint: "<feature folder> <spec id>"
---

# feature-tdd: red tests first

**Works in:** the spec's worktree
**Reads:** `specs/Sxx-<slug>.md` (sections 2, 4, 6 and 7)
**Writes (owns):** test files and `specs/Sxx-<slug>.tests.md` (the manifest)

## Steps
1. **Find edge cases.** Launch `edge-case-finder` on the spec and the code it touches.
2. **Verify them into the plan.** For each edge case that isn't in spec section 7, decide: is it covered by an
   existing row, does it need a new row (`T0x`, with a source), or is it out of scope (give the reason)? Never drop one silently.
3. **Write the tests.** Launch `test-writer` with the final row list. It writes one test per row and changes only test paths.
4. **Prove they are red.** Run the owned tests. Each must fail for the expected reason: a compile error for a missing type,
   or an assertion failure. A test that passes now is a problem. Record it.
5. **Guard.** `.claude/scripts/check_changed_paths.sh tests-only feature/<NNN>-<slug>`. Revert any violation.
6. Write the manifest `specs/Sxx-<slug>.tests.md`:
   ```
   | row | requirement | test name | file | status now (red: reason) |
   ```
7. Commit on the spec branch: `test(Sxx): red tests for <spec title>`.

## Rules
- Don't write production code in this stage. Not even a stub.
- Don't hand-edit the manifest later. Re-run this skill if the spec changes.

**Next:** `feature-execute`
