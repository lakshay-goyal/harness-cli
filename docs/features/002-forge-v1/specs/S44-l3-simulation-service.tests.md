# S44 test manifest · L3 simulation service

The Go rows are unit and command tests in `internal/requests`, `internal/repositories`, `internal/services`,
`internal/mappers` and `internal/cli`. In Go a missing type stops the whole test package from compiling, so every row
is "red: compile". The first undefined name the compiler reports for each file is given below. Every test was also
type-checked against throwaway stubs with the §4 signatures, in a scratch copy outside the repo, and `go vet` was
clean. So the only reason a row is red is the missing production code.

Shared fakes and fixtures for the service tests are in `internal/services/simulation_service_fakes_test.go`
(`fakeSimulationNodeRunner`, `simulationFakePhaseService`, `simulationFakeSpecService`, `simulationFakeIntentService`,
`simulationPathFailingFileStore`, `simulationExistsFailingFileStore`, and the x-posting fixture of §7). The project
folder is `/tmp/my project`, which has a space, so E34 is checked in every service test.

First compile error per file:
- `internal/requests/simulate_request_test.go`: undefined: SimulateRequest
- `internal/repositories/simulation_repository_test.go`: undefined: models.SimulationRun
- `internal/services/fault_plan_test.go`: undefined: models.FaultPlan
- `internal/services/ledger_assertions_test.go`: undefined: LedgerRule
- `internal/services/simulation_service_fakes_test.go`: undefined: models.SimulationSummary
- `internal/services/simulation_service_test.go`: undefined: requests.SimulateRequest
- `internal/mappers/simulation_mapper_test.go`: undefined: models.SimulationRun
- `internal/cli/simulate_command_test.go`: undefined: models.SimulationRun

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01, R02 | TestSimulateRequestValidateChecksWindowAndSeed | internal/requests/simulate_request_test.go | red: compile (undefined: SimulateRequest) |
| T35 | R29 | TestValidateSimulationRunIDAcceptsOnlyTheRunIDFormat | internal/requests/simulate_request_test.go | red: compile (undefined: SimulateRequest; ValidateSimulationRunID) |
| T02 | R21 | TestParseLedgerRulesRecognisesEachPattern | internal/services/ledger_assertions_test.go | red: compile (undefined: LedgerRule) |
| T03 | R21 | TestParseLedgerRulesRejectsUnrecognisedClauses | internal/services/ledger_assertions_test.go | red: compile (undefined: ParseLedgerRules) |
| T04 | R26 | TestEvaluateLedgerRulesUsesLocalDaysOfTheWorkflowZone | internal/services/ledger_assertions_test.go | red: compile (undefined: SimulationWindow, EvaluateLedgerRules) |
| T05 | R12, R10 | TestBuildFaultPlanIsSeededAndPure | internal/services/fault_plan_test.go | red: compile (undefined: models.FaultPlan, BuildFaultPlan) |
| T06 | R12 | TestBuildFaultPlanWithoutFiresHasNoKillRule | internal/services/fault_plan_test.go | red: compile (undefined: BuildFaultPlan) |
| T07 | R11, R28 | TestSimulationRepositorySavesFaultPlanAndRunAtomically | internal/repositories/simulation_repository_test.go | red: compile (undefined: models.SimulationRun, NewSimulationRepository) |
| T08 | R15, R29 | TestSimulationRepositoryFindOutputsReadsTheThreeFiles | internal/repositories/simulation_repository_test.go | red: compile (undefined: apperrors.ErrSimulationOutputUnreadable) |
| T08 | R29 | TestSimulationRepositoryFindRunReturnsTheSavedRun | internal/repositories/simulation_repository_test.go | red: compile (undefined: NewSimulationOutputReader) |
| T09 | R29, R05 | TestSimulationRepositoryFindLatestRunAndCompiledEntry | internal/repositories/simulation_repository_test.go | red: compile (undefined: NewSimulationRepository) |
| T10 | R04, R07, R09, R10, R22, R25, R26, R27, R28 | TestSimulateXPostingWeekForecastsFifteenWeekdayPostsAndNoWeekendPosts | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest, NewSimulationService) |
| T11 | R08, R10 | TestSimulateMakesRunIDFromClockAndRandomSource | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T12 | R11, R12 | TestSimulateWithFaultsWritesSeededPlanAndPassesItToTheHarness | internal/services/simulation_service_test.go | red: compile (undefined: BuildFaultPlan) |
| T13 | R17 | TestSimulateDuplicateIdempotencyKeyFailsNoDuplicateEffects | internal/services/simulation_service_test.go | red: compile (undefined: models.AssertionNoDuplicateEffects) |
| T14 | R18 | TestSimulateMissingFireFinishedFailsNoLostItems | internal/services/simulation_service_test.go | red: compile (undefined: models.AssertionNoLostItems) |
| T15 | R19, R20 | TestSimulateChecksEveryFailureWasNotified | internal/services/simulation_service_test.go | red: compile (undefined: models.AssertionFailuresNotified) |
| T16 | R22 | TestSimulateUnrecognisedSimulatedClockCriterionIsUnknown | internal/services/simulation_service_test.go | red: compile (undefined: models.AssertionSourceCriterion) |
| T17 | R22, R26 | TestSimulateWeekendPostsFailTheNoWeekendCriterion | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T18 | R23, R24 | TestSimulateAddsConstraintAndVerifyBlockAssertions | internal/services/simulation_service_test.go | red: compile (undefined: models.AssertionSourceConstraint, models.AssertionSourceNodeVerify) |
| T19 | R13, R14, R15, R16 | TestSimulateHarnessProblemsBecomeErrorInfraOrUnknown | internal/services/simulation_service_test.go | red: compile (undefined: models.SimulationSummaryFileName) |
| T20 | R13 | TestSimulateCancelledContextReturnsCancelled | internal/services/simulation_service_test.go | red: compile (undefined: apperrors.ErrSimulationCancelled) |
| T21 | R03, R05, R06, R07, R08 | TestSimulatePreconditionsStopBeforeTheHarness | internal/services/simulation_service_test.go | red: compile (undefined: SimulationSettings) |
| T21 | R05, R06 | TestSimulateNodeErrorsKeepTheirCause | internal/services/simulation_service_test.go | red: compile (undefined: apperrors.ErrSimulationNotBuilt) |
| T22 | R04 | TestSimulatePassesSpecAndIntentErrorsThrough | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T23 | R28 | TestSimulateReturnsSavingErrorWhenStorageFails | internal/services/simulation_service_test.go | red: compile (undefined: apperrors.ErrSavingSimulation) |
| T24 | R30 | TestSimulatePhaseStartsThePhaseFirst | internal/services/simulation_service_test.go | red: compile (undefined: SimulationService) |
| T25 | R31, R32, R33 | TestSimulatePhaseMapsLayerStatusToPhaseAndError | internal/services/simulation_service_test.go | red: compile (undefined: SimulationService) |
| T26 | R29 | TestFindLatestSimulationReturnsNotFoundOrLoadingError | internal/services/simulation_service_test.go | red: compile (undefined: apperrors.ErrSimulationNotFound, apperrors.ErrLoadingSimulation) |
| T27 | R27, R36 | TestSimulationMapperBuildsTimelineLinesAndCleansText | internal/mappers/simulation_mapper_test.go | red: compile (undefined: models.SimulationRun, ToTimelineLine, ToSimulationDTO) |
| T27 | R27 | TestSimulationMapperKeepsEveryLineAndHandlesRunsWithoutOutputs | internal/mappers/simulation_mapper_test.go | red: compile (undefined: ToSimulationDTO) |
| T28 | R34 | TestSimulateCommandPrintsForecastAndAssertions | internal/cli/simulate_command_test.go | red: compile (undefined: models.SimulationRun, newSimulateCommand) |
| T28 | R34 | TestSimulateCommandCapsTheTimelineAtFiftyLines | internal/cli/simulate_command_test.go | red: compile (undefined: newSimulateCommand) |
| T29 | R35 | TestSimulateCommandWithJSONPrintsOneDTO | internal/cli/simulate_command_test.go | red: compile (undefined: dtos.SimulationDTO, mappers.ToSimulationDTO) |
| T30 | R02, R34 | TestSimulateCommandWithBadWindowExitsWithInvalidInput | internal/cli/simulate_command_test.go | red: compile (undefined: newSimulateCommand) |
| T31 | R36 | TestSimulateCommandPrintsRunThenReturnsFailure | internal/cli/simulate_command_test.go | red: compile (undefined: apperrors.ErrSimulationFailed, apperrors.ErrSimulationNotBuilt) |
| T32 | R09, R15, R25 | TestSimulateCompiledXPostingWeekShowsFifteenWeekdayPosts | tests/e2e/wave_05_e2e_test.go (S45) | not written here: e2e (handed to wire-wave-5) |
| T33 | R11, R17, R19 | TestSimulateWithFaultsKeepsLedgerFreeOfDuplicates | tests/e2e/wave_05_e2e_test.go (S45) | not written here: e2e (handed to wire-wave-5) |
| T34 | R05, R30 | TestSimulateBeforeBuildExitsWithGateNotPassed | tests/e2e/wave_05_e2e_test.go (S45) | not written here: e2e (handed to wire-wave-5) |
| T36 | R02 | TestSimulateCommandWithNonNumericSeedExitsWithInvalidInput | internal/cli/simulate_command_test.go | red: compile (undefined: newSimulateCommand) |
| T37 | R03 | TestSimulateAcceptsStateDirectoryThatCleansToProjectForge | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T38 | R05, R11 | TestSimulateStorageErrorsBeforeTheHarnessArePreparingErrors | internal/services/simulation_service_test.go | red: compile (undefined: apperrors.ErrPreparingSimulation) |
| T39 | R07 | TestSimulateChoosesTimeZoneFromSpecThenIntentThenUTC | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T40 | R08 | TestSimulateUsesUTCAndCutsTheStartToTheMinute | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T41 | R13 | TestSimulateCancelAfterHarnessFinishedKeepsTheResult | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T42 | R14 | TestSimulateHarnessStderrNoteIsLastLineCleanedAndCut | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T43 | R15 | TestSimulateSummaryOfAnotherRunIsErrorInfra | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T44 | R18 | TestSimulateNoLostItemsHandlesRetriesAndEmptyRuns | internal/services/simulation_service_test.go | red: compile (undefined: models.AssertionNoLostItems) |
| T45 | R27 | TestSimulateTimelinePayloadPreviewIsCompactAndCutByRune | internal/services/simulation_service_test.go | red: compile (undefined: requests.SimulateRequest) |
| T46 | R29 | TestFindLatestSimulationRejectsDanglingOrHostilePointer | internal/services/simulation_service_test.go | red: compile (undefined: apperrors.ErrLoadingSimulation) |

No row is green-before.

## New rows (not in spec section 7)

| row | source | proves |
|---|---|---|
| T36 | finder E02 | `--seed=abc` and `--seed=` exit 2 naming `seed` (R02), not Cobra's plain exit 1; service not called |
| T37 | finder E03 | FORGE_DIR `/p/.forge/` and `/p/./.forge` pass R03 after `filepath.Clean`; the `--faults` path is clean |
| T38 | finder E05, E16 | a `CompiledEntryExists` store error, or a failing fault-plan save, gives `ErrPreparingSimulation` (exit 1, cause kept) before node runs |
| T39 | finder E08 | zone order spec `tz` → intent `owner_timezone` → `UTC`; a `tz` of only spaces counts as blank |
| T40 | finder E11 | a non-UTC clock at 10:00:59.9 CET gives `run-20261128T090059-0a1b2c` and start `2026-11-28T09:00:00Z` |
| T41 | finder E17 | a cancel that arrives after a successful `Run` keeps and saves the result |
| T42 | finder E19 | exit-1 note: last non-empty stderr line, control characters → `?`, ≤ 200 characters cut on a rune boundary; empty stderr still notes the abort |
| T43 | finder E24 | `summary.run_id` of another run → `error_infra` naming `summary.json`, no assertion |
| T44 | finder E26 | 0 planned fires → `0/0 fires finished` pass; a retried fire (two `fire_finished`) counts once; unreadable `data` does not count as finished |
| T45 | finder E35 | payload preview is compact JSON cut after 120 runes + `…`; exactly 120 kept whole; `null` stays `null` |
| T46 | finder E38 | `latest.json` naming a run without `result.json`, or holding `../../etc`, → `ErrLoadingSimulation` (exit 1) |

## Edge-case decisions (finder cases not in section 7)

- E01 uppercase unit, empty, sign, trailing space and overflowing digits: covered by T01 (cases added; the overflow case must be rejected, never panic).
- E02 `-1` and `4294967296`: covered by T01 and T30. Non-numeric and empty `--seed`: new row T36.
- E03 trailing slash and `.` segments: new row T37. A symlinked project folder is out of scope: R03 is a string check after `filepath.Clean` (D10). Resolving links would read the disk inside a guard, and the harness gets the same folder anyway.
- E04 nil `RandomSource`, relative `ProjectDirectory`: covered by T21 (cases "nil random source", "relative project directory").
- E05 `CompiledEntryExists` store error: new row T38.
- E06 node missing, too old, unreadable (runner and text): covered by T21 (table) and its second test `TestSimulateNodeErrorsKeepTheirCause` (cause kept, the runner's `ErrNodeVersionUnreadable` returned as the same value, no version call when not built).
- E07 spec or intent missing: covered by T22.
- E08 whitespace-only `tz`: new row T39. A zone name with a unicode character is covered by T21 "E07 bad zone" (any `LoadZone` failure takes that path).
- E09 failing and short random read: covered by T21 (cases "E08 random source fails", "short random read").
- E10 same run id twice, leftover plan overwritten: covered by T11 (two runs on the same store with faults on, same plan bytes).
- E11 non-UTC, sub-minute clock: new row T40.
- E12 project folder with a space: covered by T10 and T12. The fixture's project is `/tmp/my project` and the arguments are compared exactly.
- E13 `--faults` with 0 planned fires: covered by T06 (pure) and T12 (cases "webhook" and "cron that does not parse").
- E14 boundary seeds: covered by T05 (seeds 0, 15, 4294967295 with 1, 2 and 10000 planned fires).
- E15 `CountFireTimes` with start on a fire time or a DST gap: out of scope. S10 owns and tests it (`internal/cron/fire_times.go:34`, `internal/cron/fire_times_test.go:236`). S44 only passes the window.
- E16 plan save fails: new row T38.
- E17 cancel before `Run`: covered by T20 (case "cancelled before the run"). Cancel after success: new row T41.
- E18 runner timeout: covered by T19 (case "runner timeout", `context.DeadlineExceeded` with the caller's context alive gives `error_infra`).
- E19 empty, long, unicode and control-character stderr: new row T42.
- E20 exit code 3 and a signal kill: covered by T19 (cases "exit 3", "killed by a signal" with exit -1).
- E21 summary missing, invalid or version 2; missing ledger or transcript read as empty: covered by T08 and T19.
- E22 CRLF, no final newline, lines over 64 KB: covered by T08 (cases added).
- E23 aborted summary: covered by T19 (case "E14 aborted summary").
- E24 `summary.run_id` mismatch: new row T43. A `fires.planned` mismatch with Forge's own count is out of scope. Forge counts fires only for the fault plan, and S35's summary is the authority on fires. A mismatch inside the summary is already caught by `no_lost_items` (T14).
- E25 whitespace-only key, very long key: covered by T13 (cases "whitespace key", "very long key", with the message kept to ≤ 200 characters).
- E26 `planned` 0, unreadable `data`, retried fire: new row T44.
- E27 `Slack:#ops`, ` slack :x`, `slack` without a colon, `me@example.com`: covered by T15 (cases added).
- E28 blank `fire_run_id`: covered by T15 (case "blank fire run id" must fail, never pass).
- E29 tabs, newlines, unicode digits, N over 10000, `≤3`, `no more than`: covered by T02 and T03 (cases added).
- E30 Tokyo, DST, partial days: covered by T04. An entry outside (start, end] is out of scope, because S35 only fires inside the window (S35 §4.3), so a ledger entry outside it cannot be produced.
- E31 partial last 7-day block: covered by T04 (cases "per week with partial last block pass/fail").
- E32 empty scope: covered by T04 ("empty scope fails exactly", "empty scope passes at most").
- E33 a node id with characters outside `[a-z0-9_]`: out of scope. S05 rejects such ids (`internal/services/spec_service_guards.go:122`), so `node_<id>_<n>` always gets a valid id. The recognised and unrecognised constraint and verify entries are covered by T18.
- E34 every assertion pass or unknown: covered by T16 (an unknown criterion makes the layer unknown) and T10 (all pass gives pass).
- E35 rune cut and `null`: new row T45. Invalid JSON is out of scope, because a ledger line that decodes always holds valid JSON in `payload`. T08 rejects any other line.
- E36 `Mon 02 Jan 15:04` versus the §4.1 comment: covered by T10 (`Mon 30 Nov 09:00`) and T27. Only the wording differs, and the format is the same.
- E37 `latest.json` write fails after `result.json`: covered by T23 (case `latest.json`).
- E38 dangling pointer, hostile run id in `latest.json`: new row T46.
- E39 a rerun while the phase is `running`: out of scope. S03's `StartPhase` resumes a running phase (`internal/services/phase_service.go:22`), and S44 only passes its errors through (T24).
- E40 exit mapping, `--json`, 120 entries, `BlockPhase` failing: covered by T25, T28, T29 and T31.

## Decisions taken while writing the tests (D?? until merged)

- D?? · 2026-12-09 · S44: a store error from `CompiledEntryExists` (not "not found"), and a failing `SaveFaultPlan`, both return `ErrPreparingSimulation` (exit 1) with the cause kept, before node runs. The spec ties `ErrSavingSimulation` only to the run save (R28). Both failures happen while preparing the run · source: default (finder E05, E16; T38) · by: feature-tdd
- D?? · 2026-12-09 · S44: R07 trims the spec `tz` and the intent `owner_timezone` first, so a value of only spaces counts as blank and falls through to the next source · source: default (finder E08; T39) · by: feature-tdd
- D?? · 2026-12-09 · S44: for an `unknown` layer, R31's "first note" is the first note that explains the status, not the `zone … · seed … · faults …` line that §4.6 puts first · source: default (spec R31 versus §4.6; T25) · by: feature-tdd
- D?? · 2026-12-09 · S44: a `fire_finished` event whose `data` does not decode as `FireFinishedData` is ignored, so its fire counts as not finished and `no_lost_items` fails (fail closed). A fire with several `fire_finished` events (retries) counts as finished once · source: default (finder E26; T44) · by: feature-tdd
- D?? · 2026-12-09 · S44: a `summary.json` whose `run_id` is not the run Forge started is unreadable output. The layer is `error_infra` with a note naming `summary.json`, and no assertion runs · source: default (finder E24; T43) · by: feature-tdd
- D?? · 2026-12-09 · S44: `FindLatestSimulation` returns `ErrLoadingSimulation` (exit 1), not `ErrSimulationNotFound`, when `latest.json` exists but names a run without `result.json`, or holds a run id outside the R08 format. The repository must not read a path built from such an id · source: default (finder E38; T46) · by: feature-tdd
- D?? · 2026-12-09 · S44: `forge simulate` turns a flag-parse error (for example `--seed=abc`) into `ErrInvalidInput` naming the flag (exit 2), as R02 asks, instead of Cobra's plain error (exit 1) · source: default (finder E02; T36) · by: feature-tdd
- D?? · 2026-12-09 · S44: a whitespace-only idempotency key counts as blank (R17), and the `no_duplicate_effects` message stays at most 200 characters, so a very long key is shortened · source: default (finder E25; T13) · by: feature-tdd
- D?? · 2026-12-09 · S44: a notify text with no `:` uses the whole trimmed text as the connector candidate (`"slack"` gives `slack`). Uppercase (`Slack:#ops`) fails `^[a-z][a-z0-9_-]*$`, so there is no connector · source: default (spec R20; finder E27; T15) · by: feature-tdd
- D?? · 2026-12-09 · S44: a cancel that arrives after `NodeRunner.Run` returned without an error does not discard the run. R13 applies only when `Run` returns an error · source: spec R13 (finder E17; T41) · by: feature-tdd
- D?? · 2026-12-09 · S44: the JSONL reader accepts CRLF line endings (a trailing `\r` is JSON whitespace) and lines over 64 KB, because it splits on `\n` and does not use `bufio.Scanner` · source: spec §4.5 (finder E22; T08) · by: feature-tdd

Code note for the build step: spec §4.1 lists `EffectWrite` and `EffectExternalWrite` in `internal/models/simulation.go`, but both already exist with the same values in `internal/models/tool_call.go:11-12`. Redeclaring them does not compile, so the build must reuse the existing constants. The tests only use `models.EffectExternalWrite`.
