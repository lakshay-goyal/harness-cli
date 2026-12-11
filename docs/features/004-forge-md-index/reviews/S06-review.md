# S06 · wire-wave-3 · review

Two rounds. Reviewer: `code-reviewer`, diff base `feature/004-forge-md-index`. Fixer: `code-fixer` (round 1 only;
round 2 had no fixer-owned finding). The lead re-ran the checks after each round.

## Findings
| id | severity | where | finding | owner | status |
|---|---|---|---|---|---|
| F01 | blocker | `tests/e2e/forge_md_e2e_test.go:207` | gocritic `stringXbytes` on the `.git/HEAD` comparison, so `make lint` (and `make verify`) failed | fixer | fixed in eac9e09 (`bytes.Equal`) |
| F02 | major | `internal/app/app.go:208`; manifest X02 | no row proved that a service which captured PhaseService while the App was built gets the wrapped one. T06/T10 call `App.PhaseService` directly, so mutant M11 (the wrap moved to the end of `newApplication`) survived all 12 rows | reviewer: human (new test row) | fixed in 7abe986: the X02 disposition was a feature-tdd error ("folded into T06/T10"). A feature-tdd re-run (D103) added row T13 `TestSigningTheIntentThroughTheBinaryListsTheIntentFileInForgeMd`: `forge intake` then `forge intent sign` through the binary, with `.forge/intent.yaml` absent from FORGE.md after the draft and listed once after signing. Round 2 confirmed that M11 fails T13 while T06 passes |
| F03 | minor | `internal/app/app_forge_index_test.go:266-269` | T10 checked the candidate state with `strings.Contains(state, "\"passed\"")`, which any phase matches | fixer | fixed in eac9e09 (`CurrentState()`, intake status `passed`) |
| F04 | nit | `tests/e2e/forge_md_e2e_test.go` (5 places) | bare `t.Fatal(err)` | fixer | fixed in eac9e09 |
| F05 | nit | `internal/app/app_forge_index_test.go:227-233` | T09 mixed arrange and assert | fixer | fixed in eac9e09 |
| F06 | nit | `internal/app/app_forge_index_test.go:324, 341` | the literal `LIVE-GOAL-TEXT` appeared twice | fixer | fixed in eac9e09 (`forgeIndexLiveGoalMarker`) |
| F07 | nit | `tests/e2e/forge_md_e2e_test.go:49-52` | if `EvalSymlinks` failed, the code silently fell back to the raw parent | fixer | fixed in eac9e09: the helper keeps its section 4 signature and no longer resolves links; callers pass a folder that `newForgeIndexProjectDirectory` resolved, and that helper fails the test if resolving fails |

What the reviewer checked:
- **Section 4 contract:** call order `addProjectServices → useLiveLogin → useLiveForgeIndex → wrapPhaseServiceToGrowForgeIndex → addContractServices → addEventLogService → addAgentServices`. There is one wrap call site (`app.go:208`). Nothing reads PhaseService between its construction (`:399`) and the wrap. ProfileService is first read by the tool gate (`:463`), after its wrap (`:460-462`). A candidate keeps its PhaseService unwrapped and its ProjectService keeps the candidate-folder index service. `addUpdateService` fills `ForgeIndexService` (`:1353`). A nested candidate factory stays on the live file (T09).
- **Mutants**, run in scratch copies outside the worktree:
  - Killed:
    - no ProfileService wrap: T04, T08, T11
    - no PhaseService wrap: T06, T10
    - candidate wrapped with the live or its own index: T10, T12
    - `useLiveForgeIndex` dropped: T08, T09, T11
    - the `addUpdateService` field dropped: T08, T09, T11
    - the nil guard removed: T12
    - wrap at the end of `newApplication` (M11): T13
  - Equivalent:
    - double wrap (D20 de-duplicates)
    - wrap after `addEventLogService` or after `addAgentServices` (M10): no service built before that spot calls `CompletePhase`; the event log uses PhaseService only as `BuildCostRecorder`, which is forwarded unchanged
- **Rows that pass before the change:** T01–T03 are S04 hand-overs. T05, T07 and T12 are guards, and T12 kills three mutants. The reviewer accepted both groups as recorded in the manifest.
- **Changed-line coverage of `app.go`:** 100%. Every changed statement was hit. Package `internal/app` is at 82.0%.
- **Test quality:** `t.Helper()` in every helper. The sentinel `S06-SENTINEL-NOT-A-KEY` is the only secret-like text. `GIT_CEILING_DIRECTORIES` is set and inherited `GIT_*` variables are stripped. No `t.Parallel` in rows that call `t.Setenv`. Symlink rows skip with `NOT RUN (symbolic links unsupported)`, and every e2e row calls `requireGit` first.
- **Spec text:** the D80 row places the PhaseService wrap in `useLiveForgeIndex`. Section 4 and D98 put it in `wrapPhaseServiceToGrowForgeIndex`. Recorded as D102 and not counted as a code finding.

Open for the human (not findings of this diff):
- OQ1 (no recorded system prompt; T04 proves the seam), OQ2 (T06 proves R12.1 by a direct CompletePhase; T13 now also covers the binary sign path), OQ4 (T07 does not assert the warn lines), OQ7, OQ8 and D99 stay as the spec's accepted defaults.
- Round-2 wording note: T13's comment cites R12.1, and D103 says T13 guards the D98 wrap position rather than replacing T06's proof. Both are true; no change made.
- **Possible flaky test** (build-feature note after S05): `go test -count=1 ./internal/services/shared/ ./internal/app/ ./internal/cli/...` was run 8 times in this worktree, with exit 0 all 8 times. Three full `make verify` runs saw no FAIL line in `test` or `test-race`. The failure did not reproduce, so no test can be named and nothing points at 004.

## Checks (lead's final run: `GOFLAGS=-count=1 make verify` on 7abe986, exit 0, last line `verify: all checks above ran`)
| check | result | evidence |
|---|---|---|
| fmt-check | passed | no `Not formatted` output |
| vet | passed | `go vet ./...` and `go vet -tags e2e ./...` |
| build | passed | `bin/forge` built at 7abe986 |
| test | passed | 81 packages `ok`, 0 FAIL |
| test-race | passed | 80 packages `ok`, 0 FAIL, no `DATA RACE` |
| test-e2e | passed | `ok harness_cli/tests/e2e 170.840s`; the 8 S06 e2e rows (T01–T07, T13) ran, none skipped |
| test-sidecars typescript | passed | `typescript-sidecar: passed (4 skipped: NOT RUN)`: 4 subtests NOT RUN |
| test-sidecars python | NOT RUN | `python-sidecar: NOT RUN (pytest is not installed)` |
| test-runtime | passed | `typescript-runtime: passed` |
| cover | passed | `coverage: total 93.4% (minimum 60%)` |
| lint | passed | `0 issues.` |
| owned rows | passed | 13/13 test functions (T01–T13) green, T08 with both subtests |
| Windows symlink behaviour | NOT RUN | macOS only |

## Verdict
**Ready.** 0 blockers and 0 majors are open, and `make verify` is green. Merging the spec branch into
`feature/004-forge-md-index` is for the human to decide. This stage did not merge.
