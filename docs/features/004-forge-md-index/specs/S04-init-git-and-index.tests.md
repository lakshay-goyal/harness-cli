# S04 · init-git-and-index · test manifest

Written by `feature-tdd` on 2026-12-11 in worktree `../harness_cli-worktrees/004-S04` (branch `feature/004-S04-init-git-and-index`).
Every row is red now: the packages fail to compile because `sharedmodels.GitSetupResult`, `ProjectInitOutcome`,
`GitInitialized`/`GitAlreadyRepository`/`GitSkipped`, `sharedmappers.ToProjectInitDTO`, `sharederrors.NewErrProjectInitCancelled`,
`App.ForgeIndexService`, the new `NewProjectService(projectRepository, forgeIndexService, gitRunner, projectDirectory, logger, currentTime)`
and `InitProject(ctx, request) (ProjectInitOutcome, error)` do not exist yet (`go vet ./...`, checked by the lead).
Tests use the real merged S01 `testutil.FakeGitRunner`, S02 repository and S03 `ForgeIndexService` on `storage.NewMemoryFileStore()`.
Guard: `.claude/scripts/check_changed_paths.sh tests-only feature/004-forge-md-index` → ok.

## Edge cases added by edge-case-finder (verified into the plan)
| id | case | disposition |
|---|---|---|
| N01 | ctx already done before the git step | folded into T24 (table case: git still asked, then `ErrProjectInitCancelled`) |
| N02 | ctx cancelled after FORGE.md, before `state.json` | out of scope: R01.5/D61 check the ctx once, after git; a later Ctrl-C finishes init (exit 0 or 1). No requirement asks for more |
| N03 | `ctx.Err()` is `DeadlineExceeded` | folded into T23 (table of `Canceled`, `DeadlineExceeded`) |
| N04 | a git call's own timeout vs. a done ctx | covered by T04 (`context.Canceled` returned with a live ctx → skip) |
| N05 | blank project folder | covered by T04's `ErrInvalidInput` case (the real runner returns it for a blank folder) |
| N06, N07 | forge folder equal to or outside the project root; paths with spaces or backticks | out of scope: `ForgeFolderPathFromProjectRoot` and the point line are S03's (S03 T07, T08) |
| N08 | pre-004 project with `state.json` but no FORGE.md | intended: exit 4 before FORGE.md (R02.2); T10 proves nothing is written |
| N09 | FORGE.md is a directory or a dangling link | out of scope: S02/S03 `ForgeIndexExists` (S03 T30 covers the link) |
| N10, N11 | project folder is a file / read-only | same result as E13 (git skip, then `ErrWritingForgeIndex`); covered by T08, T13 |
| N12, N13 | relative `FORGE_PROJECT_DIR`; App with injected stores and blank config | E18/E21: T17 sets both folders; every App in `cli_test.go` that runs `init` sets `ProjectDirectory` to a temp folder (`newTestApp`) |
| N14 | very long or multi-line goal | covered by E15/T06 (R05.1 passes the goal through) |
| N15, N16 | `%` verbs in the reason; 200/201-character and multi-byte boundaries | folded into T05 (`100%s done`, exactly 200, `199×a + éé`, trailing spaces at the cut) |
| N17 | rerun after a FORGE.md failure reports git as already a repository | out of scope for a unit test: the fake's answer is fixed; T08 proves the rerun succeeds |
| N18 | rerun after a `state.json` failure reports FORGE.md `kept` | folded into T09 |
| N19 | two `forge init` at once | out of scope: no locking exists today (atomic writes keep files whole) |
| N20 | half-written FORGE.md | covered by `LocalFileStore.WriteFile` (temp file + rename) |
| N21, N22 | `forge new` cancel / FORGE.md failure | covered: `createProjectWhenMissing` returns the error unchanged (`pipeline_service.go:283-284`), T24 and T08 prove the errors (spec section 7 note) |
| N23 | nil command context | covered: the command tests run through `command.Execute`; T15 sets its own context |
| N24, N25 | fake not ctx-aware; clock | T24 uses its own `cancellingGitRunner`; fixed clock is enough |
| risk | `TestMetricsNorthStarDefaultsToTheProjectFolder` now runs real git in its temp project folder | `GIT_CEILING_DIRECTORIES` set; the north-star service reads only named `.forge` files, so a new `.git` or FORGE.md does not change its assertion |

## Deviations from the spec's test plan (recorded, not hidden)
- T10's `existsFailingFileStore` already exists in `internal/services/shared/phase_service_test.go:102`; T10 reuses it.
- T11–T15 use the package's own `runCommandForTest` (it wraps `clitest.RunCommand`'s shape): an in-package test that imports
  `internal/cli/clitest` would be an import cycle (`clitest` imports `sharedcommands`); `status_command_test.go` does the same.
- T10 and T14 delete FORGE.md between the two runs and assert it stays absent, which proves the second run never wrote it
  (stronger than "bytes unchanged", which a kept file would also satisfy).
- T05 has two extra cases implied by R03.2: `\x7f` → `?`, and a blank first line (`"\nabc"`) → `unknown error`.

## Rows
| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R10 | TestToProjectInitDTOBuildsTheGitAndForgeIndexLines, TestToProjectInitDTOWithANilStateGivesAnEmptyNameAndPhase | internal/mappers/sharedmappers/project_mapper_test.go | red: compile (`sharedmodels.GitSetupResult`, `ToProjectInitDTO` undefined) |
| T02 | R01.1 | TestInitProjectRunsGitInitWhenTheFolderIsNotARepository | internal/services/shared/project_service_test.go | red: compile (new `NewProjectService` / `InitProject` signatures) |
| T03 | R02.1 | TestInitProjectLeavesAnExistingRepositoryAlone | internal/services/shared/project_service_test.go | red: compile |
| T04 | R03.1 | TestInitProjectSkipsGitWithAWarningWhenGitFails | internal/services/shared/project_service_test.go | red: compile |
| T05 | R03.2 | TestInitProjectGitSkipReasonIsOneShortLine | internal/services/shared/project_service_test.go | red: compile |
| T06 | R04.1, R04.4, R05.1 | TestInitProjectWritesForgeIndexIntoTheProjectStore, TestInitProjectWritesThePlaceholderWhenTheGoalIsEmpty | internal/services/shared/project_service_test.go | red: compile |
| T07 | R04.1 | TestInitProjectKeepsAnExistingForgeIndex | internal/services/shared/project_service_test.go | red: compile |
| T08 | R04.2, R01.2 | TestInitProjectReturnsWritingErrorAndSavesNoStateWhenForgeIndexFails | internal/services/shared/project_service_test.go | red: compile |
| T09 | R04.3, R01.2 | TestInitProjectReturnsSavingErrorAfterWritingForgeIndex | internal/services/shared/project_service_test.go | red: compile |
| T10 | R02.2 | TestInitProjectTwiceTouchesNeitherGitNorForgeIndex, TestInitProjectReturnsLoadingErrorWhenTheStateCheckFails | internal/services/shared/project_service_test.go | red: compile |
| T11 | R10.1, R01 | TestInitCommandPrintsThreeLines | internal/cli/sharedcommands/init_command_test.go | red: compile |
| T12 | R03 | TestInitCommandExitsZeroWhenGitIsMissing | internal/cli/sharedcommands/init_command_test.go | red: compile |
| T13 | R04.2 | TestInitCommandExitsOneWhenForgeIndexCannotBeWritten | internal/cli/sharedcommands/init_command_test.go | red: compile |
| T14 | R02.2 | TestInitCommandTwiceExitsFourAndTouchesNothing | internal/cli/sharedcommands/init_command_test.go | red: compile |
| T15 | R01.3 | TestInitCommandPassesTheCommandContextToGit | internal/cli/sharedcommands/init_command_test.go | red: compile |
| T16 | R10.1 | TestInitCommandBuiltFromAServiceCreatesTheProject (T32, changed) | internal/cli/cli_test.go | red: compile (`InitProject` arity, `App.ForgeIndexService`) |
| T17 | R04.4, R01.4 | TestInitWritesStateIntoTheForgeStoreNotTheProjectStore (T34, changed) | internal/cli/cli_test.go | red: compile |
| T18 | R01.3, R10.2 | TestRunNewInitsProjectOnlyWhenNoneExists (changed) | internal/services/pipeline/pipeline_service_test.go | red: compile (`sharedmodels.ProjectInitOutcome` undefined) |
| T19 | R10.1 | TestRunCommandForTestCapturesOutputAndExitCode (T29, changed) | internal/cli/sharedcommands/command_test_helpers_test.go | red: compile |
| T20 | R04, R03 | TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir (T07, changed) | tests/e2e/wave_01_e2e_test.go | red: assertion (today init creates no project folder, no FORGE.md and prints one line); compiles with `-tags e2e` |
| T21 | R01 | TestInitMakesTheProjectFolderAGitRepository | tests/e2e/forge_md_e2e_test.go | not written here: handed to wire-wave-3 (S06) |
| T22 | R02 | TestInitLeavesAnExistingRepositoryAlone | tests/e2e/forge_md_e2e_test.go | not written here: handed to wire-wave-3 (S06) |
| T23 | R01.5 | TestErrProjectInitCancelledExposesCodesAndMessage | internal/apperrors/sharederrors/project_errors_test.go | red: compile (`NewErrProjectInitCancelled` undefined) |
| T24 | R01.5 | TestInitProjectStopsWithCancelledErrorWhenCtxEndsDuringGit | internal/services/shared/project_service_test.go | red: compile |

Call-site migration (section 5 row 12, D64) is in the same commit: the six `newTestProjectService` copies, the
`InitProject(context.Background(), …)` sites, and the pipeline and bench fixtures (own project store, `FakeGitRunner{InsideRepository: true}`, `/test/project`).
