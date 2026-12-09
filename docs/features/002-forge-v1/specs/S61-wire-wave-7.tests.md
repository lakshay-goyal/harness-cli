# S61 · Wire wave 7: test manifest

Written by `feature-tdd` on 2026-12-09. Run:
`go test ./internal/cli/... -run 'WaveSeven|CompileListsEveryTarget|VerifyThroughTheApp|DeployRunTimeoutForMonitors|BadSidecarSetting'` and
`go test -tags e2e -run 'TestVerify|TestBuildVerifySimulate|TestMonitorTrips|TestHistoryAndRollback|TestCompile|TestUserCanPromote|TestRecipesPromote|TestBadDeployRunTimeout' ./tests/e2e/...`

Red proof:
- `internal/cli` fails to build: every error is `application.VerifyService`, `MonitorService`, `VersionService` or
  `RecipePromotionService` undefined on `*app.App` (checked with `-gcflags=-e`: no other kind of error). So T01 to T05 and T22 are
  "red: compile". `internal/app` still builds and passes.
- The e2e rows build and fail on an assertion against the real binary: `unknown command "verify"` (and `history`, `rollback`),
  `unknown compile target "n8n"; known targets: typescript`, and `unknown flag: --from` for `recipes promote`.
- Full-ladder rows (T09 to T14) skip with "node >= 22.18 not available" on a machine without Node; here Node 24 is present and they ran red.
- T26 is green-before: it guards behaviour S53 already wired (a bad deploy setting is a stand-in `DeployService`, `forge version` still works).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02, R06, R07, R08, R10 | TestNewAppWithDependenciesBuildsEveryWaveSevenService | internal/cli/cli_test.go | red: compile (undefined: App.VerifyService, MonitorService, VersionService, RecipePromotionService) |
| T02 | R06 | TestAppBuildsWithABadDeployRunTimeoutForMonitors | internal/cli/cli_test.go | red: compile (undefined: App.MonitorService, App.VerifyService) |
| T03 | R05 | TestCompileListsEveryTarget | internal/cli/cli_test.go | red: compile (same package build failure); after compile it would fail: message lists only `typescript` |
| T04 | R09 | TestRootCommandRegistersWaveSevenCommands | internal/cli/cli_test.go | red: compile (same package build failure); after compile: `verify`, `monitor`, `history`, `rollback`, `recipes promote` not found |
| T05 | R03 | TestVerifyThroughTheAppWritesTheHTMLPage | internal/cli/cli_test.go | red: compile (same package build failure); after compile: `verify` is an unknown command |
| T06 | R02, R11, R12 | TestVerifyFastPathApprovesTheGateForAReadOnlyWorkflow | tests/e2e/wave_07_e2e_test.go | red: assertion (exit 1, unknown command "verify") |
| T07 | R04, R11, R14 | TestVerifyBlocksWhenAnAgentNodeHasNoRecordedRuns | tests/e2e/wave_07_e2e_test.go | red: assertion (expected exit 7, got 1, unknown command "verify") |
| T08 | R02, R11 | TestVerifyWritesAReportThatDecodes | tests/e2e/wave_07_e2e_test.go | red: assertion (forge verify exit 1, unknown command) |
| T09 | R02, R11 | TestVerifyWritesTraceabilityWithL4Criteria | tests/e2e/wave_07_e2e_test.go | red: assertion (exit 1, unknown command "verify") |
| T10 | R02, R11 | TestVerifyRunsTheHolisticJudgeAndMarksAFallback | tests/e2e/wave_07_e2e_test.go | red: assertion (exit 1, unknown command "verify") |
| T11 | R11 | TestVerifyWithAnUnknownJudgeFailsAtTheFirstJudgingStep | tests/e2e/wave_07_e2e_test.go | red: assertion (stderr names no FORGE_JUDGE: unknown command "verify") |
| T12 | R02, R11 | TestVerifyLayerL1EvaluatesTheDraftNodeWithAFixtureLLM | tests/e2e/wave_07_e2e_test.go | red: assertion (exit 1, unknown command "verify") |
| T13 | R12 | TestBuildVerifySimulateRunWithoutSeededPhases | tests/e2e/wave_07_e2e_test.go | red: assertion (verify exit 1, unknown command) |
| T14 | R06, R09, R11 | TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun | tests/e2e/wave_07_e2e_test.go | red: assertion (forge verify exit 1 in the journey; `monitor` is also unknown) |
| T15 | R07, R09, R11 | TestHistoryAndRollbackOnRealBinary | tests/e2e/wave_07_e2e_test.go | red: assertion (forge history exit 1, unknown command) |
| T16 | R05, R11 | TestCompileToN8nWritesImportableFiles | tests/e2e/wave_07_e2e_test.go | red: assertion (exit 2, unknown compile target "n8n") |
| T17 | R05, R11 | TestCompileAgentSDKTargetWritesTheAgentProject | tests/e2e/wave_07_e2e_test.go | red: assertion (exit 2, unknown compile target "agent-sdk") |
| T18 | R05, R11 | TestCompileAgentSDKTargetRefusesTheXPostingSpec | tests/e2e/wave_07_e2e_test.go | red: assertion (message is "unknown compile target", not "exactly one agent node") |
| T19 | R08, R09, R11 | TestUserCanPromoteARecurringClaimIntoANewRecipeVersion | tests/e2e/wave_07_e2e_test.go | red: assertion (unknown flag: --from) |
| T20 | R08, R11 | TestRecipesPromoteWithoutAnAnswerChangesNoRecipe | tests/e2e/wave_07_e2e_test.go | red: assertion (unknown flag: --from) |
| T21 | R13 | none (reviewer check: `grep -n "wire-wave-7" docs/features/002-forge-v1/README.md`) | docs/features/002-forge-v1/README.md | not a Go test; checked by the reviewer after the docs change |
| T22 | R14 | TestAppBuildsWithABadSidecarSettingAndNoAgentEvalRunner | internal/cli/cli_test.go | red: compile (undefined: App.VerifyService) |
| T23 (new) | R07, R09 | TestHistoryAndRollbackWithNoVersionStore | tests/e2e/wave_07_e2e_test.go | red: assertion (history exit 1, rollback exit 1: unknown commands) |
| T24 (new) | R05 | TestCompileUnknownTargetListsEveryTargetOnTheRealBinary | tests/e2e/wave_07_e2e_test.go | red: assertion (known targets: typescript only) |
| T25 (new) | R14 | TestVerifyWithABadSidecarSettingStillBlocksAnUnrecordedAgentNode | tests/e2e/wave_07_e2e_test.go | red: assertion (expected exit 7, got 1: unknown command "verify") |
| T26 (new) | R06 | TestBadDeployRunTimeoutKeepsVersionWorkingAndDeployNamesTheVariable | tests/e2e/wave_07_e2e_test.go | green-before: guards S53 D05 (stand-in deploy service names FORGE_DEPLOY_RUN_TIMEOUT); must stay green after wiring |

## Edge-case decisions (finder E01 to E36 not in spec section 7)

| finder id | decision |
|---|---|
| E01, E02, E03, E11, E12, E22, E23, E26, E28, E31, E32, E34 | covered by spec rows (T03/T24, T16, T18, T07, T07, T10, T11, T14, T15, T20, T19, T04) |
| E04 | covered by T02 and the new T26. The 30-minute fallback of `monitorRunTimeout()` is unexported, so it is only checked by review (package `app` has no wave 7 test row; adding one would be a new `internal/app` test file, deferred as out of the Owns cell) |
| E05 | out of scope: `LoadDeployConfig` owns the range check of the run timeout (S51); a zero value is S51/S55 behaviour (S55 says a zero timeout makes latency unknown). Reviewer note |
| E06 | covered by the spec and S50 repository logic: `ReportRepository` picks "latest" by parsing minute and number, not by name sort (`report_repository.go` `pickLatestReportName`); T08 decodes both reports |
| E07 | handled inside T08: the same-minute `-2` assertion is only required when both runs fell in the same UTC minute |
| E08, E09 | out of scope for this wire spec: the failing-renderer path is S54's `ErrWritingVerifyHTML` (S54 tests); the adapter has no logic beyond the one call. Reviewer check |
| E10 | out of scope (S50 owns redaction and UTF-8) |
| E13 | out of scope for a new row: a corrupt `cases.jsonl` is S54 R26/S58 behaviour |
| E14 | new row T25 (verify exits 7 with a bad sidecar setting) plus T22 |
| E15, E17, E18 | out of scope: path edge cases are S58 and S45 `absoluteForgeDirectory` behaviour (S53 T22 covers a relative FORGE_DIR); no new row |
| E16 | out of scope: no injection seam in `app.go`, so constructor error parts are reviewer-checked against the constants in spec section 4.1 |
| E19, E20, E21 | out of scope: verify guards and flag errors are S54 tests (`verify_command_test.go`, `verify_service_test.go`) |
| E24 | covered by T07 |
| E25 | out of scope: monitor with no deployment is S55 service behaviour |
| E27 | out of scope: S55 D06 and S48 own the judge model value |
| E29 | new row T23 |
| E30 | out of scope: half-written version is S56 behaviour (`historyEntry` marks it incomplete in S56 tests) |
| E33 | out of scope: promote flag errors are S60 tests |
| E35 | covered by T04, which counts each wave 7 root command exactly once |
| E36 | out of scope for a test row: a grep check (`grep -n "NewSecretScanner()" internal/app/app.go`) is left to the reviewer, per R10 |
