# S53 test manifest

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R02 | TestFindHumanLabelsReturnsOnlyTheNewestSessionOfTheRun | internal/services/acceptance_human_label_source_test.go | red: compile (undefined: NewAcceptanceHumanLabelSource) |
| T02 | R03 | TestFindHumanLabelsReturnsRepositoryErrorUnchanged | internal/services/acceptance_human_label_source_test.go | red: compile (undefined: NewAcceptanceHumanLabelSource) |
| T03 | R01, R05 | TestNewAppWithDependenciesBuildsWaveSixServices | internal/cli/cli_test.go | red: compile (app.App has no field BuildService, ApprovalService, ...) |
| T04 | R04 | TestRootCommandRegistersWaveSixCommands | internal/cli/cli_test.go | red: compile (same package as T03); after it compiles, `build` and the other nine commands are unknown |
| T05 | R05 | TestNewAppWithABadDeployerUsesAStandInDeployService | internal/cli/cli_test.go | red: compile (app.App has no field DeployService) |
| T06 | R16 | TestWaveSixSkipReasonIsTheSpecWording | tests/e2e/wave_06_e2e_test.go | green-before: guards the skip helper of S45 (`waveFiveNodeIsReady`) that every R16 row calls through `waveSixRequireNode` |
| T07 | R08 | TestBuildRefusesNarrowedWriteAllowlist | tests/e2e/wave_06_e2e_test.go | red: assertion (`forge build` is an unknown command, exit 1, not 2) |
| T08 | R06 | TestBuildWithScriptedBuilderWritesBodiesAndApprovesGate | tests/e2e/wave_06_e2e_test.go | red: assertion (`forge build` unknown command, exit 1) |
| T09 | R07 | TestBuildRerunReusesBodies | tests/e2e/wave_06_e2e_test.go | red: assertion (`forge build` unknown command) |
| T10 | R09 | TestSimulateCompiledXPostingWeekShowsFifteenWeekdayPosts | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |
| T11 | R10 | TestSimulateWithFaultsKeepsLedgerFreeOfDuplicates | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |
| T12 | R11 | TestAcceptAfterSimulationApprovesTheGate | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |
| T13 | R12 | TestAcceptRejectedBlocksTheSimulatePhase | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |
| T14 | R13 | TestReportWritesAnHTMLPageForTheLatestReport | tests/e2e/wave_06_e2e_test.go | red: assertion (`report` unknown command, exit 1, not 3) |
| T15 | R14 | TestDeployWithCrontabInstallsOneForgeBlock | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |
| T16 | R15 | TestFakeDeployRunWaitsForApprovalThenSucceeds | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |
| T17 | R17 | review: `grep -n "forge build"` and `grep -n "forge deploy"` in the two README files | docs/features/002-forge-v1/README.md, docs/features/README.md | review row, no Go test; checked by the reviewer |
| T18 | R03, E02, E03 | TestFindHumanLabelsWithACorruptOrMissingLabelsFile | internal/services/acceptance_human_label_source_test.go | red: compile (undefined: NewAcceptanceHumanLabelSource) |
| T19 | R02, E06-E09 | TestFindHumanLabelsChoosesTheNewestSessionPerRunAndKeepsIds | internal/services/acceptance_human_label_source_test.go | red: compile (undefined: NewAcceptanceHumanLabelSource) |
| T20 | R05, E10, E11 | TestBadDeployerExitsTwoOnDeployCommandsAndKeepsApprovalsWorking | internal/cli/cli_test.go | red: compile (app.App has no field ApprovalService, ...) |
| T21 | R05, E12, E13 | TestNewAppWithDependenciesBuildsWithEachDeployerChoice | internal/cli/cli_test.go | red: compile (app.App has no field DeployService) |
| T22 | R05, E14, E17 | TestNewAppWithDependenciesBuildsWithARelativeForgeDirectory | internal/cli/cli_test.go | red: compile (app.App has no field DeployService) |
| T23 | R04, E24 | TestEarlierWaveCommandsStillRegisteredAfterWaveSix | internal/cli/cli_test.go | red: compile (same package); then `build` is unknown |
| T24 | R05, E12, E19 | TestNewDeployerPicksTheAdapterOfTheResolvedChoice | internal/app/app_wave_six_test.go | red: compile (undefined: newDeployer, unavailableDeployService) |
| T25 | R05, E14 | TestNewDeploySettingsCopiesTheResolvedValues | internal/app/app_wave_six_test.go | red: compile (undefined: newDeploySettings) |
| T26 | D05, E10, E19 | TestUnavailableDeployServiceReturnsItsReasonEverywhere | internal/app/app_wave_six_test.go | red: compile (undefined: unavailableDeployService) |
| T27 | R05, E03, E10 | TestBadDeployerSettingKeepsVersionAndFailsDeployWithTheBinary | tests/e2e/wave_06_e2e_test.go | red: assertion (`deploy` unknown command, exit 1, not 2) |
| T28 | E26 | TestDeployBeforeAcceptanceFailsClosed | tests/e2e/wave_06_e2e_test.go | red: assertion (`deploy` unknown command, exit 1, not 5) |
| T29 | E28 | TestAcceptTwiceAppendsASecondSession | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |
| T30 | E15 | TestDeployWorksInAProjectFolderWithASpace | tests/e2e/wave_06_e2e_test.go | red: assertion (build step exits 1) |

## Edge case decisions

| edge case | decision |
|---|---|
| E01 | covered by T01 (and S53 spec E01) |
| E02 | new row T18 (missing file gives an empty, non-nil list) |
| E03 | covered by T02; T18 adds the real repository with a corrupt file |
| E04 | covered by T01 |
| E05 | covered by T01; T19 adds the highest session first or in the middle of the file |
| E06 | new row T19 |
| E07 | new row T19 (empty run id, session 0, negative sessions) |
| E08 | new row T19 |
| E09 | new row T19 |
| E10 | covered by T05; T20 and T27 add the command level and the real binary |
| E11 | covered by T05 in spirit; stand-in for any `LoadDeployConfig` failure is the same code path. T20 only uses `bogus`. A launchd setting without a LaunchAgents folder is not tested separately |
| E12 | new rows T21 (the App builds with each choice) and T24 (adapter type per choice) |
| E13 | T03, T05, T20, T21 and T22 all set FORGE_DEPLOYER explicitly; T21 also checks nothing is written to the launch agents folder |
| E14 | new rows T22 (relative FORGE_DIR) and T25 |
| E15 | new row T30 (project folder with a space, fake crontab) |
| E16 | out of scope: `filepath.Abs` fails only when the working directory is gone; it cannot be forced without a production seam |
| E17 | T22 builds with a relative FORGE_DIR; a failing `absoluteForgeDirectory` is covered by the E16 decision |
| E18 | covered by T05 (approvals and runs stay real) and T20 |
| E19 | new row T24 and T26 (compile-time assertion `var _ services.DeployService = unavailableDeployService{}`) |
| E20 | out of scope for tests: every new test name uses `waveSix`, `wireSix`, `labelSource` prefixes and was grepped; the production names are fixed by the spec |
| E21 | out of scope: S51 owns the zone; e2e rows assert counts only for weekdays and use no times |
| E22 | covered by D03 in review; T03 only checks the services exist |
| E23 | covered by T03 (all nine fields non-nil) |
| E24 | covered by T04 and T23 |
| E25 | out of scope: exit codes of flags and arguments belong to the S46, S49 and S51 tests |
| E26 | new row T28 (deploy before acceptance, exit 5); simulate before verify is covered by the spec E08 and D07 seeding |
| E27 | covered by T09 |
| E28 | new row T29 |
| E29 | covered by T15; the second `undeploy` belongs to S51 |
| E30 | covered by the fake crontab of the spec E09 (used in T15 and T30) |
| E31 | out of scope: S51 owns it |
| E32 | covered by T07 |
| E33 | out of scope: S46 owns failure halfway through a build |
| E34 | covered by the spec E05 (exit 9); every builder entry in the script uses the exact first prompt line; no separate row |
| E35 | covered by T06 |
| E36 | covered by existing `TestVersionComparisonReadsPartsAsNumbers` (S12) for `waveTwoVersionIsAtLeast`; S45's helper uses it |
| E37 | T10 asserts 15 posts and no times; no fixed clock is available in e2e (noted for the executor: the 7-day window always has 5 weekdays) |
| E38 | covered by T11 (the run id is read from stdout) |
| E39 | covered by T13 |
| E40 | no-report case in T14; corrupt JSON and latest-of-several belong to S50 |

## Notes for the executor

- The e2e helpers in the spec section 4.4 are named with the `waveSix` prefix and reuse S45's `waveFive*` helpers (the spec's names `seedSignedXPostingProject` and the like do not exist in the repo).
- T10 checks `mode simulate` by looking for the word `simulate` in each ledger line. S27's `LedgerEntry` Go model has no mode field; if the TS ledger has none either, change the assertion to the real field and record the decision.
- Fixtures: the sim runtime reads `tests/fixtures/llm_responses.json` and `tests/fixtures/connector_responses.json` (one connector file), not several per-connector files.
