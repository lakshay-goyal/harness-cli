# S06 · wire-wave-3 · test manifest

Written by `feature-tdd` on 2026-12-11 in worktree `../harness_cli-worktrees/004-S06` (branch `feature/004-S06-wire-wave-3`).
Two new test files, no production change (`check_changed_paths.sh tests-only feature/004-forge-md-index`: ok).

- `internal/app/app_forge_index_test.go` (package `app`, D95): the package fails to compile because
  `agentAdapters.ForgeIndexService` does not exist yet (`app_forge_index_test.go:234`, `:240`, T09). In a scratch copy
  with only that field added (no wiring), T08–T11 fail on their assertions and T12 passes (see its row).
- `tests/e2e/forge_md_e2e_test.go` (`//go:build e2e`, package `e2e`, D82): compiles; T04 and T06 fail on assertions
  against today's unwrapped wiring. T01–T03, T05 and T07 pass today (see their rows).

**Re-run 2026-12-11 (D103):** the review (F02) showed that X02 was not covered by T06/T10, which call `App.PhaseService`
directly. This re-run adds row T13 through the real binary. It is written after the production change, so its red
proof is a mutant: with `wrapPhaseServiceToGrowForgeIndex` moved to the end of `newApplication` (M11), T13 fails with
`expected .forge/intent.yaml listed once after signing, got 0 times`, while T06 still passes.

## Notes
- **Spec text fix (D102):** the D80 row says the PhaseService wrap sits in `useLiveForgeIndex`. Section 4, D94 and D98
  put it in `wrapPhaseServiceToGrowForgeIndex`, called right after `useLiveForgeIndex`. D98 wins; the tests follow
  section 4. The spec is not hand-edited.
- **Stale line numbers (X01):** the spec's `app.go` line citations predate S04/S05 (`:371` is now `:394`, `:410` is `:434`,
  `useLiveLogin` is `:399-413`, the factory is `:1357-1391`). The build follows function names.
- **Rows that pass before the change:** T01–T03 are S04 behaviour handed over as e2e rows (S04 T21, T22 and the R04/R05
  binary check); they prove the merged S04 code through the real binary and cannot be red in S06. T05, T07 and T12
  are guards: they pass on the unwrapped services and fail if the wiring wraps the wrong profiles (T05), lets a
  linked FORGE.md through (T07), or wraps a candidate's PhaseService with any index service (T12). They are kept
  as regression rows, not as red proof.
- **Git environment (X09, X10):** `forgeIndexProjectEnvironment` drops inherited `GIT_DIR`, `GIT_WORK_TREE`,
  `GIT_INDEX_FILE`, `GIT_OBJECT_DIRECTORY`, `GIT_COMMON_DIR` and sets `GIT_CEILING_DIRECTORIES` to the parent resolved with
  `filepath.EvalSymlinks` (macOS `/var` → `/private/var`). Every e2e row resolves its temp folder first.
- **Serial (X11):** T04–T07 use `t.Setenv` (D85) and never call `t.Parallel()`.
- **Extra helpers (not in section 4):** e2e `newForgeIndexProjectDirectory`, `hasAnyPrefix`, `forgeIndexPromptOf`,
  `forgeIndexCompleteIntake`, `forgeIndexSecondLine`; app `prepareCandidateFolders`, `systemPromptOf`, `completeIntake`,
  `readFileBytes`, `writeFileBytes`, `requireNoFile`, `replaceWithLinkToSecret`.

## Edge cases added by edge-case-finder (verified into the plan)
| id | case | disposition |
|---|---|---|
| X01 | spec's `app.go` line numbers are stale | note above; no test (the build follows names) |
| X02 | every consumer must get the wrapped live PhaseService (event log, verify, build, update deps, exec, pipeline) | new row T13 (re-run, D103): `forge intent sign` completes intake through the intake service, which captured PhaseService while the App was built. A wrap moved after `addAgentServices` (M10) is equivalent: no service built between the wrap and there calls `CompletePhase` (the event log uses it only as `BuildCostRecorder`, forwarded unchanged) |
| X03 | the tool gate is built from the wrapped ProfileService | covered by the existing tool-gate tests in `internal/app` and `internal/services/shared`, which keep passing; the decorator forwards `GetProfile`, `ListProfiles`, `GetToolCatalog` unchanged (`forge_index_profile_service.go:107-119`) |
| X04 | live PhaseService wrapped exactly once | folded into T06 and T10 (intent point listed exactly once); a double wrap is not observable through the list because D20 de-duplicates, so the single call site is checked in review |
| X05 | a candidate builds its own nested update factory | folded into T09: the candidate's factory also carries the live ForgeIndexService |
| X06 | a candidate ProjectService keeps the candidate-folder index service | covered by T08 "live file deleted" (no FORGE.md appears in either folder) and T12 |
| X07 | live forge-folder points vs candidate layout | out of scope: D99, OQ8 |
| X08 | relative paths or a path with spaces | out of scope: S04 owns `forge init` paths (S04 F01 covers an absolute project folder); the rows use absolute temp paths |
| X09 | inherited `GIT_*` variables and git config | folded into `forgeIndexProjectEnvironment` (note above); the binary's runner already strips them (`git_runner.go:42`, D33) |
| X10 | `GIT_CEILING_DIRECTORIES` through a symlinked temp folder | folded into T01/T02 via resolved temp folders |
| X11 | `t.Setenv` with parallel tests | folded into T04–T07 (serial) |
| X12 | `NewApp` may hold a running core | out of scope: the scripted core starts no process and `App` has no Close; `FORGE_CORE=scripted` (D85) |
| X13 | 15 lines vs a trailing newline | folded into T03: `strings.Count(text, "\n") == 15` |
| X14 | unicode, long or tag-holding goal | out of scope: S03 and S05 unit tests |
| X15 | `forge init` twice | out of scope: S04 |
| X16 | FORGE.md write failure on CompletePhase | out of scope: S05 unit tests |
| X17 | `CompletePhase` on a wrong state | out of scope: S05 unit tests |
| X18 | timestamps vary | folded into the helpers: `testutil.FixedClock()` in unit rows, no timestamp assertions |
| X19 | `OpenWorkspace` returns no ProfileService | accepted limit (D95): T08 reaches the candidate prompt through `newApplication` with the factory's own shared adapters; T09 proves the factory field and T10 uses `OpenWorkspace` |

## Rows
| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestInitMakesTheProjectFolderAGitRepository | tests/e2e/forge_md_e2e_test.go | passes today: S04 behaviour handed over (S04 T21) |
| T02 | R02 | TestInitLeavesAnExistingRepositoryAlone | tests/e2e/forge_md_e2e_test.go | passes today: S04 behaviour handed over (S04 T22) |
| T03 | R04, R05 | TestInitWritesForgeMdAtTheProjectRootWithTheGoal | tests/e2e/forge_md_e2e_test.go | passes today: S04 behaviour through the binary |
| T04 | R08.1 | TestBuilderPromptFromTheWiredAppCarriesForgeMd | tests/e2e/forge_md_e2e_test.go | red: assertion, no `<project_index file="FORGE.md">`, state.json point or data line (ProfileService unwrapped) |
| T05 | R08.2 | TestJudgeAndVerifierPromptsCarryNoForgeMd | tests/e2e/forge_md_e2e_test.go | passes today: guard (unwrapped service) |
| T06 | R12.1 | TestCompletingIntakeListsTheIntentFileOnceInForgeMd | tests/e2e/forge_md_e2e_test.go | red: assertion, `.forge/intent.yaml` listed 0 times (PhaseService unwrapped) |
| T07 | R12.2, R04 | TestForgeMdLinkedToASecretIsNeitherInlinedNorRewritten | tests/e2e/forge_md_e2e_test.go | passes today: guard (unwrapped service) |
| T08 | R08.3 | TestCandidateBuilderPromptCarriesTheLiveForgeMd | internal/app/app_forge_index_test.go | red: compile (package); with the field only, assertion "expected the live FORGE.md block in the builder prompt" |
| T09 | R08.4 | TestUpdateFactoryHandsCandidatesTheLiveForgeIndexService | internal/app/app_forge_index_test.go | red: compile, `agentAdapters` has no field `ForgeIndexService` |
| T10 | R12.3, R12.5 | TestCandidatePhaseLeavesTheLiveForgeMdByteIdentical | internal/app/app_forge_index_test.go | red: compile (package); with the field only, assertion "expected the live PhaseService to add .forge/intent.yaml" |
| T11 | R12.4 | TestCandidateNeverReadsALinkedLiveForgeMd | internal/app/app_forge_index_test.go | red: compile (package); with the field only, assertion "exactly one warn line … got 0" |
| T12 | R08.5 | TestCandidateWithoutASharedForgeIndexServiceStillBuilds | internal/app/app_forge_index_test.go | red: compile (package only); with the field only it passes: guard against wrapping a candidate's PhaseService |
| T13 | R12.1, D98 (source: X02, review F02) | TestSigningTheIntentThroughTheBinaryListsTheIntentFileInForgeMd | tests/e2e/forge_md_e2e_test.go | added after the change (D103): passes now; red against mutant M11 (wrap at the end of `newApplication`): "expected .forge/intent.yaml listed once after signing, got 0 times" |
