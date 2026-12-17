# Progress: feature 012 (append only)

Live spend running total: see the last line that says `live spend`.

- 2026-12-17 · setup · done · branch, docs commit, `npm ci` in sidecars/typescript, Python 3.12 venv at ../harness-cli-worktrees/.venv-012 (put its bin first in PATH for every check)
- 2026-12-17 · ledger · done · rows extracted from S01 to S11 by three reader agents
- 2026-12-17 · ledger check · done · two independent agents compared the ledger with S01 to S05 and S06 to S11; about 125 missing or split rows added
- 2026-12-17 · baseline · done · `make verify` exit 0 at 36dcd9d, coverage 95.8 percent, e2e 692 s; typescript-sidecar passed with 4 cases skipped on purpose (test of a host without SDK). live spend: 0 USD
- 2026-12-17 · briefs · done · slices 1 to 8 written; red tests of slice 1 (6f40c73) and slice 3 (b17101f) committed
- 2026-12-17 · slices 1, 3, 4 · validation failed, fixes running · slice 1: 4 majors, slice 3: 1 blocker and 2 majors, slice 4: 3 majors. live spend: 0.0011 USD
- 2026-12-17 · coordinator · stopped · usage limit reached, nothing merged yet. State: slice 1 ac20584 fixed, needs a second validation (page-read estimate was 23 percent too low once, S08-076) and a review; slice 3 3620dce reviewed, open findings in reviews/slice-03-review.md; slice 8 e9010eb reviewed, open findings in reviews/slice-08-review.md; slice 4 65f0997 plus the D43 round, which its implementer is still testing in the worktree. Merge order 3, 8, 1, 4. live spend: about 0.0041 USD
- 2026-12-17 · coordinator · continued · fixes of slices 3 and 8, second validation of slice 1, second fix round of slice 4
- 2026-12-17 · coordinator · slice 4 · 26a4c25 reviewed: 1 blocker, 3 majors, 5 minors, being fixed (reviews/slice-04-review.md)
- 2026-12-17 · coordinator · slice 8 · 38895df fixes F02 to F06; F07 and F01 open
- 2026-12-17 · coordinator · slice 6 · started (red), stacked on slice 4
- 2026-12-17 · coordinator · slice 1 · second validation of ac20584 failed: web search fees missing, page reads estimated too low (reviews/slice-01-validation-2.md); third attempt started. live spend: about 0.0283 USD
- 2026-12-17 · coordinator · slice 6 · red tests 2f89385, implementation started
- 2026-12-17 · coordinator · slice 3 · 924e435 fixes F01 to F08; integration branch merged in (5ec3a72); second review and make verify started
- 2026-12-17 · coordinator · slice 4 · d3d3db49 fixes F01 to F09; the status line of D62 and one more check of config writes are being added, then second review
- 2026-12-17 · coordinator · slice 3 · make verify exit 0 at 5ec3a72 (4 TypeScript sidecar cases NOT RUN, as in the baseline); second review: 2 majors (reviews/slice-03-review-2.md), being fixed before the merge
- 2026-12-17 · coordinator · slice 4 · 29fece1f adds the status line and stops one more silent config write; second review started
- 2026-12-17 · coordinator · slice 1 · third round: search fees and V03 to V08 committed (fd9079b, 427162a), review started; exact helper cost moved to slice 1b (D69). live spend: about 0.0677 USD
- 2026-12-17 · coordinator · slice 6 · 61fa1c26 implemented (its agent reports make verify exit 0), slice 4 merged in, validation started
- 2026-12-17 · coordinator · slice 3 · re-check of c7f95ceb: R01 and R02 closed, new major N01 (names masked), being fixed; running gate stopped because the code changes
- 2026-12-17 · coordinator · slice 1 · 427162a reviewed: 1 blocker (a damaged hash in package-lock.json), 3 majors, 10 minors, being fixed
- 2026-12-17 · coordinator · slice 4 · second review of 29fece1f: 2 blockers, 2 majors, 4 minors (reviews/slice-04-review-2.md); third attempt with one rule in one place (D75)
- 2026-12-17 · coordinator · slice 6 · a0f69b43: not-run builds are blocked (exit 7), tests repaired; make verify exit 2 there only because of the red slice 4 test R01; validation started
- 2026-12-17 · coordinator · slice 1 · review findings fixed up to 7050f073, integration branch merged in; second review and make verify started
- 2026-12-17 · coordinator · slice 3 · re-check of 835a90b6: behaviour right, tests for it missing (P01), 3 small fixes; gate stopped and repeated afterwards
- 2026-12-17 · coordinator · slice 10 · brief written (slices/10-tool-limits.md), decision D80; starts after slice 2
- 2026-12-17 · coordinator · slice 1 · second review: 0 blockers, 2 majors (cost unknown for healthy products, AI steps without a model name), 6 minors (reviews/slice-01-review-2.md); gate at a323a1c7 stopped during e2e because the code changes, counts as not run
- 2026-12-17 · coordinator · slice 3 · 57d0225f closes P01 to P03 and P05 (17 of 17 mutations caught, report of its agent); make verify started at 739da9a7
- 2026-12-17 · coordinator · slice 2a · started (red), stacked on slice 1 (D83)
- 2026-12-17 · coordinator · slice 1 · 41374a03 fixes R01, R02 and the minors; last re-check started
- 2026-12-17 · coordinator · slice 4 · third attempt 5db92bf1: one finder for the framework (D75); its agent reports the full e2e package passed (199 passed, 1 skipped) and a 140-cell matrix; last re-check started
- 2026-12-17 · coordinator · slice 1 · re-check of 41374a03: code right, three test rows and one printed line missing, being added; then the gate
- 2026-12-17 · coordinator · slice 1 · 39edba6a adds the missing test rows (T01) and the printed dollars (T02); make verify started at 0423b232
- 2026-12-17 · coordinator · slice 6 · validation of a0f69b43 with real installs: 1 blocker, 5 majors (reviews/slice-06-validation.md), decisions D85 to D88, being fixed
- 2026-12-17 · coordinator · slice 1 · make verify exit 2 at 0423b232: one sidecar test with a 200 ms limit failed in the race run under heavy load; cause being proven
- 2026-12-17 · coordinator · slice 1 · cause proven: the test waited 200 ms also for sidecars that do answer (70 of 70 parallel copies failed, 0 of 70 after the fix, no assertion changed); make verify started again
