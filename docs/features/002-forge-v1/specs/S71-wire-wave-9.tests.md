# S71 · Wire wave 9: test manifest

Written by `feature-tdd` (steps 2-7) on 2026-12-09, branch `feature/002-S71-wire-wave-9`. Do not hand-edit; re-run the skill if the spec changes.

Status was taken with `go test -gcflags=-e -count=1 ./internal/cli` and `go test -tags e2e -run <wave 9 rows> ./tests/e2e`.
`internal/cli` fails to compile: `undefined: application.PipelineService`, `application.BenchABService` (0 other errors), so every row in it is red.
The e2e package compiles (it uses no new Go name), so those rows are red by assertion: the real binary answers `unknown command "new"` / `"research"` / `unknown flag: --baseline`.
The full-pipeline rows (T04, T05, T06, T18, T19) call `waveSixRequireNode` and skip when Node 22.18 is missing; node 24 was present when this status was taken.
The pipeline script (`waveNineMergedScript`) and the answer ids are a best effort from the step specs: `feature-execute` may need to adjust entry order (the judge catch-all entries) once the commands exist. That is a test-fixture fix, not a weakening.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02, R04 (D02, E08) | TestNewAppWithDependenciesBuildsEveryWaveNineService | internal/cli/cli_test.go | red: compile (undefined: App.PipelineService, App.BenchABService) |
| T02 | R05 (E01) | TestRootCommandRegistersWaveNineCommands | internal/cli/cli_test.go | red: compile (same package) |
| T03 | R06 (E03) | TestNewStopsAtVerifyWithABadFixBudget | internal/cli/cli_test.go | red: compile (same package) |
| T04 | R02, R03, R05, R07 (E04) | TestNewRunsTheFullPipelineWithScriptedCore | tests/e2e/wave_09_e2e_test.go | red: assertion (forge new exited 1: unknown command "new") |
| T05 | R05, R07 (E05) | TestResumeAfterPauseContinuesFromDesign | tests/e2e/wave_09_e2e_test.go | red: assertion (unknown command "new") |
| T06 | R05, R07 (E16) | TestResearchMarksLaterPhasesStale | tests/e2e/wave_09_e2e_test.go | red: assertion (forge new exited 1) |
| T07 | R07 | TestResearchFacetsWithScriptedCoreWritesClaims | tests/e2e/wave_09_e2e_test.go | red: assertion (forge research exit 1, unknown command) |
| T08 | R07 (D07, E06, E17) | TestResearchResumesAfterAFailedFacet | tests/e2e/wave_09_e2e_test.go | red: assertion (expected exit 9, got 1) |
| T09 | R07 (D06, E07, E19, E20) | TestResearchVerifiesQuotesWithoutPython | tests/e2e/wave_09_e2e_test.go | red: assertion (forge research exit 1) |
| T10 | R04, R05, R07 (D09, E02, E06, E24) | TestBenchABWithABrokenCandidateExits9 | tests/e2e/wave_09_e2e_test.go | red: assertion (expected exit 9, got 1: unknown flag --baseline) |
| T11 | R08 | none (reviewer check), automated here as T17 | docs/features/002-forge-v1/README.md | red: no `wire-wave-9` row yet (see T17) |
| T12 | R05 (E10) new | TestNewCommandThroughTheRootRefusesAWrongArgumentCount | internal/cli/cli_test.go | red: compile |
| T13 | R05 (E11) new | TestWaveNineCommandsRefuseFlagsTheyDoNotHave | internal/cli/cli_test.go | red: compile |
| T14 | R05 (E15) new | TestResumeAndResearchWithoutAProjectExitNotFound | internal/cli/cli_test.go | red: compile |
| T15 | R05 (E27) new | TestRootCommandRegistersEachWaveNineCommandOnce | internal/cli/cli_test.go | red: compile |
| T16 | R05 (E23) new | TestBenchABWithZeroWorkersExitsInvalidInput | internal/cli/cli_test.go | red: compile |
| T17 | R08 (E30) new | TestFeatureReadmeRecordsWaveNineWiringAndTheNotRunRow | internal/cli/cli_test.go | red: compile (also red by assertion: README has no wire-wave-9 row) |
| T18 | R05 (E14) new | TestNewTwiceInTheSameFolderExitsAlreadyStarted | tests/e2e/wave_09_e2e_test.go | red: assertion (unknown command "new") |
| T19 | R06 (E03) new | TestNewWithABadFixBudgetStopsAtVerifyWithExit2 | tests/e2e/wave_09_e2e_test.go | red: assertion (exit 1, unknown command "new") |
| T20 | R05 (E12) new | TestWaveNineCommandsWithAMissingAnswersFileExitThree | tests/e2e/wave_09_e2e_test.go | red: assertion (exit 1, unknown command) |

## Edge case decisions (E01-E30)
| edge case | decision |
|---|---|
| E01 | covered by T02 (names asserted sorted, not in order) |
| E02 | covered by T10; also checks no `ab` folder under out, project folder or `.forge` |
| E03 | covered by T03 (unit) and T19 (binary) |
| E04 | covered by T04 (FORGE_PROJECT_DIR=".", name from folder) and T01 (AbsoluteProjectDirectory set) |
| E05 | out of scope: name derivation and length cut are S69 T01 (`PipelineProjectName` falls back to "workflow") |
| E06 | folded into T10 (folders with spaces) |
| E07 | out of scope: a missing FORGE_PROJECT_DIR is S11/S28 start-up (`ErrBuildingApplication`), R03 says it is not this spec's |
| E08 | folded into T01 (every wave 8 dependency non-nil) |
| E09 | partly covered by T10 (no `ab` folder in the project or `.forge`); `repositorySet` is private, so no direct test |
| E10 | new row T12 |
| E11 | new row T13 |
| E12 | new row T20 |
| E13 | covered by T05 |
| E14 | new row T18 |
| E15 | new row T14 (exit 3) |
| E16 | covered by T06 |
| E17 | covered by T08 (no claims from the failed facet, others limited to one call) |
| E18 | out of scope: write atomicity belongs to `LocalFileStore` and S69's own tests |
| E19, E20 | covered by T09 (PATH without Python; a non-ASCII quote in the page and claim) |
| E21, E22 | no test: the rows never compare timestamps or run ids |
| E23 | new row T16 (`--workers 0`) |
| E24 | covered by T10 (fails before any child runs, no `exec` needed) |
| E25 | covered by `buildForgeBinary` (repo root from `runtime.Caller`, `t.Fatalf` with the build output) |
| E26 | out of scope: the goal length limit is S69 request validation |
| E27 | new row T15 |
| E28 | handled: every new name is `waveNine…` (spec §4.3 names kept as written), grepped before adding |
| E29 | handled at `make verify`: lint is reported NOT RUN |
| E30 | new row T17 (T11 automated) |

## Decisions
- D?? · T09 cannot use a local fixture server: the binary builds its web fetcher with `DefaultWebFetcherSettings`, which refuses 127.0.0.1 and non-default ports (S31 §4 test mode is not reachable from the binary). The test seeds the page cache (as S65 T22 does); the Go extractor still decides verified or rejected. · by: feature-tdd
- D?? · T08's rerun uses `forge resume` (not `forge research`), because `forge research` resets the facets and would call every facet again. · by: feature-tdd
