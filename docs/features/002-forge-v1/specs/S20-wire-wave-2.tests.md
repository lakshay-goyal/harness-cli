# S20 · Wire wave 2: test manifest

cli rows fail to compile in `internal/cli` (undefined: runAndClose, App.CoreAdapter, App.SecretScanner, App.SpecLintService, App.RecipeService, App.ProcessRunner, App.JudgeAdapter). The app row fails to compile in `internal/app` (undefined: newLintRules). Spec file names are kept (D: cli rows in `cli_test.go`); new fakes are prefixed `wire`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02, R06 | TestNewAppWithDependenciesBuildsEveryWaveTwoService | internal/cli/cli_test.go | red: compile (undefined: App.SecretScanner …) |
| T02 | R07 | TestBadCoreSettingGivesACoreThatFailsOnFirstUse | internal/cli/cli_test.go | red: compile (undefined: App.CoreAdapter) |
| T03 | R08 | TestBadJudgeSettingGivesAJudgeThatFailsOnFirstUse | internal/cli/cli_test.go | red: compile (undefined: App.JudgeAdapter) |
| T04 | R09 | TestRunAndCloseClosesTheCoreOnce | internal/cli/cli_test.go | red: compile (undefined: runAndClose) |
| T05 | R09 | TestRunAndCloseReportsACloseFailure | internal/cli/cli_test.go | red: compile (undefined: runAndClose) |
| T06 | R09 | TestRunAndCloseKeepsTheCommandExitCodeWhenCloseAlsoFails | internal/cli/cli_test.go | red: compile (undefined: runAndClose) |
| T07 | R05 | TestErrorLineRedactsLiteralSecrets | internal/cli/cli_test.go | red: compile (package); assertion once compiling (error line not redacted) |
| T08 | R04 | TestEventLogThroughTheAppRedactsSecrets | internal/cli/cli_test.go | red: compile (package) |
| T09 | R02, R06, R10 | TestUserCanLintTheXPostingSpec | tests/e2e/wave_02_e2e_test.go | red: assertion (unknown command lint) |
| T10 | R10 | TestLintOfACyclicSpecExitsWithCheckFailed | tests/e2e/wave_02_e2e_test.go | red: assertion (no lint command) |
| T11 | R10 | TestLintWithoutASpecExitsNotFound | tests/e2e/wave_02_e2e_test.go | red: assertion |
| T12 | R03, R05, R10 | TestLogsNeverContainLiteralSecrets | tests/e2e/wave_02_e2e_test.go | red: assertion (log not redacted, no lint) |
| T13 | R06, R10 | TestUserCanListAndShowRecipes | tests/e2e/wave_02_e2e_test.go | red: assertion (no recipes command) |
| T14 | R10, R11 | TestGoClientAndTypeScriptHostAgreeOnHelloAndShutdown | tests/e2e/wave_02_e2e_test.go | green-before: guards S15 host and S09 client, which already exist; needs no wiring |
| T15 | R10, R11 | TestGoClientAndPythonHostAgreeOnHelloAndShutdown | tests/e2e/wave_02_e2e_test.go | green-before: guards S16 host and S09 client, which already exist |
| T16 | R07, R10 | TestStatusWithAMissingSidecarHomeStillWorks | tests/e2e/wave_02_e2e_test.go | green-before: no core is built yet, so nothing starts; guards lazy start once wired |
| T17 | R08, R10 | TestBadJudgeSettingDoesNotBreakCommandsThatDoNotJudge | tests/e2e/wave_02_e2e_test.go | red: assertion (`recipes list` unknown command) |
| T18 | R12 | TestFeatureReadmeListsWaveTwoAndTheHandedOnRows | tests/e2e/wave_02_e2e_test.go | red: assertion (README has no wave 2 row) |
| T19 | E01 | TestBadCoreSettingDoesNotBreakCommandsThatDoNotRunAnAgent | internal/cli/cli_test.go | red: compile (package) |
| T20 | E03 | TestBadSidecarTimeoutGivesACoreThatFailsOnFirstUse | internal/cli/cli_test.go | red: compile (undefined: App.CoreAdapter) |
| T21 | E04 | TestBadCoreAndBadJudgeTogetherStillNameTheJudgeSetting | internal/cli/cli_test.go | red: compile (undefined: App.JudgeAdapter) |
| T22 | E06 | TestCorruptJudgeProfileGivesAJudgeThatFailsOnFirstUse | internal/cli/cli_test.go | red: compile (undefined: App.JudgeAdapter) |
| T23 | E12, E13 | TestRunAndCloseClosesTheCoreWhenTheCommandFails | internal/cli/cli_test.go | red: compile (undefined: runAndClose) |
| T24 | E16 | TestRunAndCloseGivesAPlainCloseErrorTheGenericExitCode | internal/cli/cli_test.go | red: compile (undefined: runAndClose) |
| T25 | E20 | TestErrorLineRedactsEverySecretInAJoinedError | internal/cli/cli_test.go | red: compile (package); assertion once compiling (no redaction) |
| T26 | E25 | TestEventLogThroughTheAppRedactsASecretInANestedField | internal/cli/cli_test.go | red: compile (package) |
| T27 | E29, R02, D02 | TestNewLintRulesListsTheDAGRuleThenTheBindingsRule | internal/app/app_lint_rules_test.go | red: compile (undefined: newLintRules) |
| T29 | E37 | TestRecipesAloneShowsHelpAndListJSONIsValid | tests/e2e/wave_02_e2e_test.go | red: assertion (no recipes command) |
| T30 | E38 | TestVersionComparisonReadsPartsAsNumbers | tests/e2e/wave_02_e2e_test.go | green-before: tests a helper of this test file (22.9 < 22.18) |

(T28 was reserved and merged into T27; no row T28.)

## Edge-case decisions
| edge | decision |
|---|---|
| E01 | covered by T02, T17; new T19 (commands still work) |
| E02 | out of scope: empty FORGE_CORE is `LoadCoreConfig` behaviour, owned by S07 config tests |
| E03 | new T20 |
| E04 | new T21 |
| E05, E08, E09, E11, E14, E15, E17, E18, E19, E27, E28, E30, E31, E35 | covered by T03, T17, T16, T13, T05, T06, T04, T07, T01, T11, T10 |
| E06 | new T22 |
| E07 | out of scope: a missing judge profile falls back to the embedded default (S08), covered indirectly by T01 |
| E10 | out of scope: path handling is S09/S17 code, not wiring |
| E12, E13 | new T23; Execute closing nothing when config.Load or NewApp fails cannot be injected, out of scope (CoreAdapter is never reached) |
| E16 | new T24 |
| E20 | new T25 |
| E21 | out of scope: scanner boundaries are S13's tests |
| E22 | out of scope: same function as T07/T25 (`printErrorAndGetExitCode`); Execute itself is not injectable |
| E23 | covered by T07 (the error line uses the nil, default scanner) |
| E24 | out of scope here: logger attribute redaction is S13's logger tests; T12 covers it end to end |
| E25 | new T26 |
| E26 | covered by T08 (fails unless the scanner is set before the event log is built) |
| E29 | new T27 |
| E32, E33, E34, E36 | out of scope: lint and recipe input handling is S12/S14 service and command tests |
| E37 | new T29 |
| E38 | new T30 |
| E39 | covered by T14, T15 (`t.Cleanup` plus double Close) |
| E40 | covered by T18; the clock is not asserted by any e2e test |
