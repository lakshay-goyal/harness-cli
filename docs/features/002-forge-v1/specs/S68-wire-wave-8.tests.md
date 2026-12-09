# S68 · Wire wave 8: test manifest

Rows T01–T16 come from spec §7 (T17 is a reviewer doc check, no test). Rows T18–T29 are new, from the edge-case-finder list.
`internal/cli` rows fail to compile until `App` has the wave 8 fields: "red: compile (undefined: App.FixLoopService, App.ClaimRecheckService, App.AdoptService, App.BenchRunnerService, App.BenchScorecardService, App.CandidateServicesFactory, App.UpdateService)". Every row in `cli_test.go` is therefore red for that reason, and each one would also fail by assertion alone (the command or field does not exist).
The e2e rows run today against a binary that has no wave 8 commands and fail as noted.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02, R04, R05, R06, R07, R11 | TestNewAppWithDependenciesBuildsEveryWaveEightService | internal/cli/cli_test.go | red: compile (undefined: App.FixLoopService …) |
| T02 | R03 | TestAppBuildsWithABadFixBudgetAndVerifyReportsIt | internal/cli/cli_test.go | red: compile; by assertion the plain S54 verify exits 2 with "not available in this build", not FORGE_FIX_MAX_TRIES |
| T03 | R08, R10 | TestCandidateFactoryOpensServicesOnTheWorkspaceFolders | internal/cli/cli_test.go | red: compile (undefined: App.CandidateServicesFactory) |
| T04 | R09 | TestCandidateFactoryRefusesWorkspaceFoldersOutsideForgeDirectory | internal/cli/cli_test.go | red: compile (undefined: App.CandidateServicesFactory) |
| T05 | R13 | TestRootCommandRegistersWaveEightCommands | internal/cli/cli_test.go | red: compile; by assertion `update`, `adopt`, `claims`, `bench` are not registered |
| T06 | R13, R14 | TestVerifyRepairsAFailingNodeWithTheScriptedBuilder | tests/e2e/wave_08_e2e_test.go | red: assertion (verify exits 6, no fix loop) |
| T07 | R13, R14 | TestVerifyWritesABlockedReportWhenTheFixBudgetRunsOut | tests/e2e/wave_08_e2e_test.go | red: assertion (exit 2, the plain command refuses --fix-budget) |
| T08 | R08, R10, R11, R13, R14 | TestUpdateFlowOnRealBinary | tests/e2e/wave_08_e2e_test.go | red: assertion (unknown command "update", exit 1) |
| T09 | R05, R13, R14 | TestAdoptN8nWorkflowOnRealBinary | tests/e2e/wave_08_e2e_test.go | red: assertion (unknown command "adopt", exit 1) |
| T10 | R04, R13, R14 | TestClaimsRecheckConfirmsAStaleClaimWithScriptedCore | tests/e2e/wave_08_e2e_test.go | red: assertion (unknown command "claims", exit 1) |
| T11 | R12, R14 | TestDeployStopsWhenABoundClaimChanged | tests/e2e/wave_08_e2e_test.go | red: assertion (`forge claims recheck` exits 1: unknown command) |
| T12 | R07, R13, R14 | TestBenchScoreReadsASeededRunDirectory | tests/e2e/wave_08_e2e_test.go | red: assertion (unknown command "bench", exit 1, wanted 7) |
| T13 | R06, R13, R14 | TestBenchRunWithFakeForgeBinaryWritesRunFolder | tests/e2e/wave_08_e2e_test.go | red: assertion (unknown command "bench", exit 1, wanted 0) |
| T14 | R14 | TestBenchRunWithDependencyFailureExitsNine | tests/e2e/wave_08_e2e_test.go | red: assertion (exit 1, wanted 9) |
| T15 | R14 | TestBenchRunRefusesABrokenTaskFolder | tests/e2e/wave_08_e2e_test.go | red: assertion (stderr says unknown command "bench", not task.yaml) |
| T16 | R03 | TestForgeVersionWorksWithABadFixBudget | tests/e2e/wave_08_e2e_test.go | green-before: nothing reads FORGE_FIX_MAX_TRIES yet; the row guards that wiring keeps `forge version` working with a bad value |
| T17 | R15 | none (reviewer check) | docs/features/002-forge-v1/README.md | not a test: reviewer greps for `wire-wave-8` |
| T18 | R03 | TestAppBuildsWithEachBadFixSettingAndVerifyNamesIt | internal/cli/cli_test.go | red: compile; assertion alone: plain verify does not name the variable |
| T19 | R03 | TestStandInFixLoopServiceReturnsTheConfigErrorFromBothMethods | internal/cli/cli_test.go | red: compile (undefined: App.FixLoopService) |
| T20 | R13 | TestVerifyFixBudgetOutOfRangeExitsTwoThroughTheWiredCommand | internal/cli/cli_test.go | red: compile; assertion alone: the plain command prints "not available in this build" |
| T21 | R09 | TestCandidateFactoryRefusesFoldersThatCleanToTheForgeDirectoryItself | internal/cli/cli_test.go | red: compile (undefined: App.CandidateServicesFactory) |
| T22 | R08 | TestCandidateFactoryOpensWorkspaceFoldersWithSpacesAndUnicode | internal/cli/cli_test.go | red: compile (undefined: App.CandidateServicesFactory) |
| T23 | R08 | TestCandidateFactoryWithARelativeForgeDirectoryKeepsTheBuildTimeFolder | internal/cli/cli_test.go | red: compile (undefined: App.CandidateServicesFactory) |
| T24 | R08 | TestCandidateFactoryOpensAMissingWorkspaceTwiceWithoutCreatingFolders | internal/cli/cli_test.go | red: compile (undefined: App.CandidateServicesFactory) |
| T25 | R08 | TestCandidateFactoryUsesTheGivenClockInAnyTimeZone | internal/cli/cli_test.go | red: compile (undefined: App.CandidateServicesFactory) |
| T26 | R12 | TestDeployWrapperDoesNotBlockAProjectWithoutClaims | internal/cli/cli_test.go | red: compile (undefined: App.ClaimRecheckService) |
| T27 | R07 | TestBenchRunWithAMissingTasksFolderExitsNonZero | tests/e2e/wave_08_e2e_test.go | red: assertion (stderr says unknown command "bench") |
| T28 | R11 | TestUpdateWithoutAnUpdateOrADeploymentExitsNotFound | tests/e2e/wave_08_e2e_test.go | red: assertion (unknown command "update", exit 1, wanted 3) |
| T29 | R05, R13 | TestAdoptRefusesACorruptFileAndAnUnknownKind | tests/e2e/wave_08_e2e_test.go | red: assertion (unknown command "adopt", exit 1, wanted 2) |

## Edge-case decisions (finder E01–E40)

| finder id | decision |
|---|---|
| E01 | covered by T02 |
| E02, E03 | new row T18 (non-numeric, negative, and token-budget values each name their own variable); T16 covers the binary side |
| E04 | new row T19 |
| E05, E06 | out of scope: `NewFixLoopService`, `NewAdoptService` and `NewUpdateService` cannot be made to fail from a test (no constructor seam, and §8 forbids changing the wave 8 files). The `ErrBuildingApplication` parts are checked in review |
| E07 | new row T20 |
| E08 | folded into T05 (verify keeps `layer`, `node`, `k`, `full`, `json`, `fix-budget`) |
| E09 | covered by T04 |
| E10 | covered by T04 |
| E11 | out of scope: a mismatched but local Forge/project pair is not a spec rule (R09 checks each folder alone) |
| E12 | new row T21. `filepath.IsLocal(".")` is true, so spec §4.2's one check would let `.`, `x/..` or `./` open the live FORGE_DIR as a "candidate". D06 says fail closed, so the build must also refuse a folder that cleans to `.`. This is an addition to §4.2's `checkWorkspaceFolders` |
| E13 | out of scope: `IsLocal` is lexical and D06 does not promise symlink safety; a symlink test needs a production decision the spec does not make. Review flag |
| E14 | new row T22 |
| E15 | new row T23 |
| E16 | covered by T13 (the working folder is named `bench project`) |
| E17 | out of scope: reaching the `absoluteForgeDirectory` error needs a deleted working folder, which is not reliable across platforms |
| E18 | new row T24 |
| E19 | covered by T03 |
| E20 | out of scope: the other candidate service clocks are not observable from outside without running them; T03 and T25 check the phase service, T08 runs the whole flow. Review flag: every `time.Now` in `app.go` must become `application.CurrentTime` |
| E21 | out of scope: the spec does not define a nil clock; S63 always passes one |
| E22 | new row T25 |
| E23, E24 | out of scope here: the adapters cannot be injected through `NewAppWithDependencies`, so "one sidecar, closed once" has no seam; S20's `runAndClose` rows and T08 cover the observable part |
| E25 | out of scope: a failing candidate build cannot be triggered from a test |
| E26 | folded into T24 (opened twice) |
| E27, E28 | out of scope: `os.Executable()` cannot be made to fail from a test |
| E29 | covered by T15 |
| E30 | new row T27 |
| E31 | covered by T12 |
| E32 | out of scope: argument-count errors of `bench score` are S66's (S66 T20) |
| E33 | covered by T05 (bench lists `run` and `score` only) |
| E34 | out of scope: the unknown-subcommand text belongs to S67's `bench` command and cobra; S71 adds `ab` |
| E35 | covered by T11 |
| E36 | new row T26 |
| E37 | out of scope here: Q02 needs a deployed project with an unconfirmed claim and a full update; it stays a review flag (RW2) |
| E38 | out of scope: a signal test is unreliable in e2e; exit 10 is S63's (S63 R31) |
| E39 | new row T28 |
| E40 | new row T29 (second run is in T09) |

## Decisions

- D?? · The T06/T07 failing node is the `guard`, not `draft`. A guard that passes every input fails its three mutants on every run (`waveSixGuardBodyTS` comment) with no fixture LLM. A failing `draft` body depends on the fixture LLM answers.
- D?? · T07's builder script has two answers that differ by a comment, each usable once. Spec §4.4 says "still-failing on every call" with `max_uses` 0, but an identical answer stops the loop as `repeated_fix` (S62 R14) and would give 1 attempt, not 2.
- D?? · The fake forge binary prints its `FORGE_DIR=` line to standard error, not as the last stdout line. S67 R18 counts a task `completed` only when every stdout line is a JSON object, so a plain text last line would make T13 `error_infra/malformed_output`. T13 reads it from `stderr.log`.
- D?? · T08 changes `draft`'s retry max from 3 to 2 (a config tuning change, re-accept `never`), so `forge update` is not stopped at the `update_accept` question (the e2e helper gives no stdin). The request text stays "also post to LinkedIn".
- D?? · T10 and T11 seed the page cache with `repositories.NewPageCacheRepository` (text and final URL), so the quote check uses no network. The scripted judge answers `supports` for the rubric "Quote support rubric".
- D?? · T12 seeds a task as scored with `forge init` plus one event in `workspace/.forge` (no verify report, so no simulation is required, S66 R05). The blocked task has `workspace/` only.
- D?? · Existing wave 7 e2e rows that call `forge deploy` start going through the claim re-check once wave 8 is wired. They need no claims change (the seeded claims have no `CheckedAt`, so the re-check runs the scripted researcher). If one of them fails after wiring, S68 execute must fix the row, not weaken it.
