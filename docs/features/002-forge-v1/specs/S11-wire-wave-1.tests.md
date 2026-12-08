# S11 · Wire wave 1: test manifest

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R03 | TestErrBuildingApplicationNamesThePartAndKeepsTheCause | internal/apperrors/wire_wave_1_errors_test.go | red: compile (undefined: NewErrBuildingApplication, ErrBuildingApplication) |
| T02 | R01, R03, R04 | TestNewAppWithDependenciesBuildsEveryWaveOneService | internal/cli/cli_test.go | red: compile (NewAppWithDependencies returns 1 value, 2 expected; PhaseService etc. undefined) |
| T03 | R02 | TestRootCommandRegistersIntentAndSpecSubCommands | internal/cli/cli_test.go | red: compile (same package failure) |
| T04 | R01, R02 | TestIntentValidateRunsThroughTheApp | internal/cli/cli_test.go | red: compile (same package failure) |
| T05 | R01, R02 | TestSpecValidateRunsThroughTheApp | internal/cli/cli_test.go | red: compile (same package failure) |
| T06 | R06 | TestForgeEnvironmentDropsInheritedForgeVariables | tests/e2e/wave_01_e2e_test.go | green-before: the helper under test lives in the test file itself (spec 4.6 puts it there); it guards the helper |
| T07 | R04, R07 | TestInitWithProjectDirectoryOutsideStillWritesStateIntoForgeDir | tests/e2e/wave_01_e2e_test.go | green-before: guards init behaviour that already exists (S02 E31) |
| T08 | R07 | TestStatusShowsPhaseTableAndUpgradesOldStateFile | tests/e2e/wave_01_e2e_test.go | green-before: guards status behaviour of S03 that already exists |
| T09 | R02, R07 | TestUserCanShowAndValidateAHandWrittenIntent | tests/e2e/wave_01_e2e_test.go | red: assertion (exit 1, unknown command "intent") |
| T10 | R07 | TestIntentValidateExitCodesWithTheRealBinary | tests/e2e/wave_01_e2e_test.go | red: assertion (exit 1 instead of 3 and 2) |
| T11 | R02, R07 | TestUserCanShowAndValidateTheXPostingSpec | tests/e2e/wave_01_e2e_test.go | red: assertion (exit 1, unknown command "spec") |
| T12 | R07 | TestSpecSchemaAndValidateExitCodesWithTheRealBinary | tests/e2e/wave_01_e2e_test.go | red: assertion (exit 1 instead of 0, 3, 2) |
| T13 | R05, R07 | TestInvalidCoreSettingDoesNotBreakVersion | tests/e2e/wave_01_e2e_test.go | green-before: no code reads FORGE_CORE yet; guards that wiring keeps it so (R05) |
| T14 | R08 | none (reviewer check, grep of README files) | docs | not a Go test |
| T15 | R03 (E20, E21) | TestErrBuildingApplicationWithoutCauseDoesNotPanic | internal/apperrors/wire_wave_1_errors_test.go | red: compile (undefined: NewErrBuildingApplication) |
| T16 | R02 (E13) | TestBareIntentAndSpecCommandsPrintHelp | internal/cli/cli_test.go | red: compile (same package failure) |
| T17 | R01 (E18) | TestNewAppWithDependenciesDoesNotTouchTheStore | internal/cli/cli_test.go | red: compile (same package failure) |
| T18 | R06 (E37) | TestForgeEnvironmentKeepsNamesThatOnlyLookLikeForgeVariables | tests/e2e/wave_01_e2e_test.go | green-before: helper is in the test file; guards the FORGE_ prefix filter |
| T19 | R02 (E34) | TestIntentAndSpecShowJSONLeaveStandardErrorEmpty | tests/e2e/wave_01_e2e_test.go | red: assertion (exit 1, unknown command) |

## Edge case decisions (not already in spec section 7)
| edge case | decision |
|---|---|
| E01, E02, E03, E04, E05, E06, E07, E08, E09, E10, E12, E22 | covered by T13, T13, T06, T07, T08, T08, T10, T10, T12, T12, T02, T09/T11 |
| E11 | out of scope: `filepath.Abs` cannot fail on darwin (spec Q01). T01 covers the error type |
| E13 | new row T16 |
| E14, E15, E17 | out of scope: `ToolGateSettings` is not exposed on `App`; resolution of paths is S08 R19 |
| E16 | out of scope here: `t.TempDir()` paths are used by every e2e test; the env entry is passed unsplit |
| E18 | new row T17 |
| E19 | out of scope: `NewApp` cannot be forced to fail; `Execute` has no test seam (Q01) |
| E20, E21 | new row T15 |
| E23 | out of scope: no global state, low risk |
| E24, E25, E26, E27 | out of scope: owned by S02, S03, S04, S05 logic and their own tests |
| E28, E29, E30, E31, E32 | out of scope: Cobra defaults; no behaviour defined by this spec |
| E33 | covered by wave 0 tests |
| E34 | new row T19 |
| E35, E38 | out of scope: S02 atomicity; Windows not targeted |
| E36 | out of scope: output of status uses stored timestamps; no clock read by the tested commands |
| E37 | new row T18 |
| E39 | helper names are fixed by spec 4.6 (grep found no clash in tests/e2e); `rowStartsWith` is a new helper in the e2e file, grep found no clash |
| E40 | `newTestApp(t)` callers all updated in cli_test.go |

## Notes
- The spec's L3 fixture says to replace `financial: false`, but `JobSearchIntentYAML` has no irreversible action. T10 sets `autonomy: L3` and appends an `irreversible_actions` list with one financial action instead.
- `--file` for `spec validate` is relative to the forge folder, so T12 writes `broken_version.yaml` into `.forge/`.
