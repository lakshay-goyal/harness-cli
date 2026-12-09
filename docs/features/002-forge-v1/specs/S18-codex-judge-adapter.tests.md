# S18 test manifest: codex judge adapter

Status of every row now: red because the package does not compile. `internal/adapters` fails with
`undefined: adapters.NewCodexJudgeAdapter, adapters.NewCoreJudgeAdapter, adapters.ProcessRequest, adapters.ProcessResult` (and `NewProcessRunner`,
`NewJudgeAdapterFromConfig`, `apperrors.ErrJudge*` once those lines are reached); `internal/config` fails with
`undefined: JudgeEnvName, CodexCommandEnvName, JudgeFallbackModelEnvName, JudgeConfig, LoadJudgeConfig`.
Helper names are prefixed `codexJudge` / `processHelper` (E55); the helper-process test is `TestCodexJudgeHelperProcess`.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R24 | TestJudgeErrorsHaveMessagesExitCodesAndErrorCodes | internal/adapters/judge_adapter_factory_test.go | red: compile (undefined: apperrors.NewErrJudgeUnavailable ...) |
| T02 | R18 | TestLoadJudgeConfigReadsDefaultsAndSetValues | internal/config/judge_config_test.go | red: compile (undefined: JudgeEnvName) |
| T03 | R19 | TestLoadJudgeConfigRejectsUnknownJudgeAndMissingScript | internal/config/judge_config_test.go | red: compile (undefined: LoadJudgeConfig) |
| T04 | R06 | TestProcessRunnerWithEmptyCommandReturnsInvalidInput | internal/adapters/process_runner_test.go | red: compile (undefined: adapters.NewProcessRunner) |
| T05 | R01, R02 | TestProcessRunnerReturnsExitCodeOutputAndUsesStdin | internal/adapters/process_runner_test.go | red: compile (undefined: adapters.ProcessRequest) |
| T06 | R03 | TestProcessRunnerWithMissingProgramReturnsNotFound | internal/adapters/process_runner_test.go | red: compile (same) |
| T07 | R04 | TestProcessRunnerKillsOnTimeoutAndCancel; TestProcessRunnerCancelKillsTheProcessGroup (unix) | process_runner_test.go; process_runner_unix_test.go | red: compile (same) |
| T08 | R05 | TestProcessRunnerCapsOutput | internal/adapters/process_runner_test.go | red: compile (same) |
| T09 | R07 | TestProcessRunnerLookPathFindsAndMissesPrograms | internal/adapters/process_runner_test.go | red: compile (same) |
| T10 | R08 | TestJudgesRejectInvalidRequests | internal/adapters/codex_judge_adapter_test.go | red: compile (undefined: adapters.NewCodexJudgeAdapter) |
| T11 | R09 | TestCodexJudgeRunsExactCommandInPrivateFolder; TestCodexJudgeModelIsOneArgumentBeforeTheDash | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T12 | R09 | TestJudgePromptEscapesMaterials | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T13 | R10 | TestCodexJudgeReturnsVerdictAndSummedUsage | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T14 | R11 | TestCodexJudgeWithMissingCodexReturnsUnavailable | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T15 | R12 | TestCodexJudgeFailuresReturnJudgeFailed | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T16 | R13 | TestCodexJudgeWithBadVerdictFileReturnsVerdictInvalid | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T17 | R14 | TestCodexJudgeTimeoutAndCancel | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T18 | R15 | TestCodexJudgeWithUnwritableTempFolderReturnsPreparingError | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T19 | R16 | TestCoreJudgeRunsFreshContextWithoutTools; TestCoreJudgeRequestModelWinsOverProfileModel | internal/adapters/core_judge_adapter_test.go | red: compile (undefined: adapters.NewCoreJudgeAdapter) |
| T20 | R17 | TestCoreJudgeVerdictRules | internal/adapters/core_judge_adapter_test.go | red: compile (same) |
| T21 | R20 | TestNewJudgeAdapterFromConfigPicksTheJudge | internal/adapters/judge_adapter_factory_test.go | red: compile (undefined: adapters.NewJudgeAdapterFromConfig, config.JudgeConfig) |
| T22 | R21 | TestCodexJudgeFallsBackToCoreWhenCodexIsMissing | internal/adapters/judge_adapter_factory_test.go | red: compile (same) |
| T23 | R22 | TestNoJudgeAvailableWhenCodexAndCoreAreMissing | internal/adapters/judge_adapter_factory_test.go | red: compile (same) |
| T24 | R23 | TestInstalledCodexThatFailsDoesNotFallBack | internal/adapters/judge_adapter_factory_test.go | red: compile (same) |
| T25 | R20, R21 | TestJudgeFallsBackWhenCodexCommandIsMissing | tests/e2e/wave_02_e2e_test.go | not written here: handed to wire-wave-2 (S20) per spec section 8 |
| T26 | R04 (E08 of edge list) | TestProcessRunnerWithCancelledContextStartsNothing | internal/adapters/process_runner_test.go | red: compile (same) |
| T27 | R04 (E09) | TestProcessRunnerWithNegativeTimeoutRunsToTheEnd | internal/adapters/process_runner_test.go | red: compile (same) |
| T28 | R05 (E10, E11) | TestProcessRunnerCapsEachStreamAndHandlesOddCaps | internal/adapters/process_runner_test.go | red: compile (same) |
| T29 | R01 (E14) | TestProcessRunnerWithUnreadStdinDoesNotHang | internal/adapters/process_runner_test.go | red: compile (same) |
| T30 | R07 (E03, E50) | TestProcessRunnerLookPathTreatsNamesAsOneProgram | internal/adapters/process_runner_test.go | red: compile (same) |
| T31 | R02 (E07) | TestProcessRunnerSignalKilledProgramHasExitCodeMinusOne (unix) | internal/adapters/process_runner_unix_test.go | red: compile (same) |
| T32 | R08 (E16, E18, E21, E22) | TestJudgesAcceptEdgeValidRequestsAndNameFirstBadField | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T35 | R10 (E12, E34, E35, E36) | TestCodexJudgeReadsOddJSONLShapes | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T36 | R09 (E25) | TestCodexJudgeUsesAbsoluteFolderWhenTempDirIsRelative | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T37 | R09 (E39) | TestCodexJudgeCallsUseDistinctFolders | internal/adapters/codex_judge_adapter_test.go | red: compile (same) |
| T38 | R15 (E44) | TestCoreJudgeWithUnwritableTempFolderReturnsPreparingError | internal/adapters/core_judge_adapter_test.go | red: compile (same) |

Rows T33 and T34 are not used (their cases were folded into T15 and T13/T35 to keep one test per behaviour group). Edge-case rows inside existing tests:
E29-E33 and E31/E32 of the finder list are table cases of T15; E27/E28 of T16; E37 of T17; E42/E43 of T20; E46/E48 of T21; E51 of T22; E45 of T23; E54 of T01/T14; E47/E50 of T02/T03.

## Edge-case decisions (finder E01-E55)

| finder id | decision |
|---|---|
| E01 | covered: T04 (nil, empty, `[""]`, spaces-only) |
| E02 | out of scope: relative or spaced program paths are OS behaviour of `exec`; T30 covers names with spaces for LookPath |
| E03 | covered: T30 (LookPath of `npx codex` fails), T02 (kept as one value), T22 (fallback) |
| E04 | out of scope: a bad working folder gives an `fs.ErrNotExist` PathError that is indistinguishable from a missing program; the judge always passes a folder it just made, so there is no row; recorded as an open point for the implementer |
| E05, E06 | covered: T14 (permission denied start error is `ErrJudgeUnavailable`, per R11 "cannot be found or started"); see decisions in the result |
| E07 | new row T31 (unix) |
| E08 | new row T26 |
| E09 | new row T27 |
| E10, E11 | new row T28 |
| E12 | covered: T35 (half line skipped) |
| E13 | out of scope: bytes are cut at the cap, not runes; the verdict comes from the file, not stdout |
| E14 | new row T29 |
| E15 | covered by the spec's D13 and T07; no extra row |
| E16 | covered: T10, T32 |
| E17 | out of scope: the rubric is trusted caller text (D06 escapes materials only) |
| E18, E19 | covered: T10 (null, trailing garbage invalid), T32 (`{}` valid) |
| E20 | covered: T12 (U+2028, `<>&` give valid escaped JSON) |
| E21 | covered: T10 (empty, true, array, null invalid), T32 (`{}` valid) |
| E22 | covered: T32 |
| E23, E24 | covered: T11 (leading-dash model is one argv item); whitespace-only model is out of scope (values are not trimmed repo-wide) |
| E25 | new row T36 |
| E26 | out of scope: a write failure on the second file needs a production injection point the spec does not define; T18 covers folder creation |
| E27, E28 | covered: T16 |
| E29, E30 | covered: T15 |
| E31 | covered: T15 ("no detail at all": only the exit code and a non-empty message are asserted) |
| E32 | covered: T15 (unicode cut by rune, exit -1) |
| E33 | covered: T15 (error event, empty message falls back to stderr); which of turn.failed and error wins is unspecified and not asserted |
| E34, E35, E36 | new row T35 |
| E37 | covered: T17 |
| E38 | covered: T11, T17 (folder removed); a failing RemoveAll is out of scope (no injection point) |
| E39 | new row T37 |
| E40 | covered: T07 (group killed), T17 (folder removed) |
| E41 | covered: T19 (profile values passed through); zero values are passed unchanged and not asserted |
| E42, E43 | covered: T20 |
| E44 | new row T38 |
| E45 | covered: T22, T23 |
| E46 | covered: T21 (nil core, missing script file) |
| E47 | covered: T03 |
| E48 | covered: T02, T21 |
| E49 | out of scope: relative script path handling belongs to S07 |
| E50 | covered: T02, T30 |
| E51 | covered: T22 (LookPath every call; codex installed mid-session) |
| E52 | covered: T17 uses a fake runner, no wall-clock wait |
| E53 | covered: unix-only tests are in `process_runner_unix_test.go` (`//go:build unix`), with stubs in `process_runner_other_test.go` |
| E54 | covered: T01, T14 |
| E55 | covered: every new package-level test name uses the `codexJudge` or `processHelper` prefix |

Note on the verify rows T07/E05 (group kill) and T31 (signal): both are `//go:build unix`.
