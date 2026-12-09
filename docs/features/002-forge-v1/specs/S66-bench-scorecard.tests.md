# S66 bench-scorecard: test manifest

All rows are red because the package does not compile yet. Every missing name is production code S66 must add:
`models.Scorecard*`, `apperrors.ErrScorecard*`, `NewScorecardRate` and the other §4.2 functions, `ScoreRunRequest`,
`BenchScorecardDependencies`, `NewBenchScorecardService`, `dtos.ScorecardDTO`, `mappers.ToScorecardDTO`, `newBenchScoreCommand`.

Shared test files (no row of their own): `internal/services/bench_scorecard_service_fakes_test.go` (world, fakes),
`internal/services/bench_scorecard_service_seeds_test.go` (artifact seed writers, checked against the real repositories).

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R15, D10 | TestNewScorecardRateIsNilForZeroDenominator | internal/services/scorecard_metrics_test.go | red: compile (undefined: NewScorecardRate) |
| T02 | R06 | TestHiddenRequirementRecalledUsesListedIntentFields | internal/services/scorecard_metrics_test.go | red: compile (undefined: IntentFieldsForRecall, HiddenRequirementRecalled) |
| T03 | R08 | TestMustCatchGapMatchingIsCaseInsensitive | internal/services/scorecard_metrics_test.go | red: compile (undefined: MustCatchGapFound, ForgeGapMatchesAny) |
| T04 | R07, R14 | TestCountQuestionEventsAndEventWallTime, TestScoreRunWallTimeTargetIsUnderFifteenMinutes | internal/services/scorecard_metrics_test.go | red: compile (undefined: CountQuestionEvents, EventWallTime, NewBenchScorecardService) |
| T05 | R11 | TestIsForgeVerifiedNeedsPassVerdictAndL4 | internal/services/scorecard_metrics_test.go | red: compile (undefined: IsForgeVerified) |
| T06 | R10 | TestSpecValidityCountsFirstEmitPassesOnly | internal/services/scorecard_metrics_test.go | red: compile (undefined: NewBenchScorecardService; goes through ScoreRun because no §4.2 function counts variants) |
| T07 | R13, R15 | TestBuildScorecardHeadlineSumsScoredTasks, TestBuildScorecardHeadlineWithNoScoredTasksHasNilRates | internal/services/scorecard_metrics_test.go | red: compile (undefined: BuildScorecardHeadline) |
| T08 | R01 | TestScoreRunRejectsBlankRunDirectoryAndRepeatedTasks | internal/services/bench_scorecard_service_test.go | red: compile (undefined: ScoreRunRequest) |
| T09 | R02, R03 | TestScoreRunLoadsTasksFromTheTaskSet | internal/services/bench_scorecard_service_test.go | red: compile (undefined: NewBenchScorecardService, apperrors.ErrScorecardTask*) |
| T10 | R04, R06-R14, R16 | TestScoreRunScoresACompleteTask, TestScoreRunChecksOnlyVerifiedClaimsOfTheFixture | internal/services/bench_scorecard_service_test.go | red: compile (undefined: models.Scorecard, NewBenchScorecardService) |
| T11 | R05 | TestScoreRunBlocksTasksWithInfraEvidence | internal/services/bench_scorecard_service_test.go | red: compile (undefined: NewBenchScorecardService) |
| T12 | R05, R12, R13 | TestScoreRunScoresRefusedAndFailedRuns, TestScoreRunWithoutIntentRecallsNothing, TestScoreRunWithoutGapsFileFindsNoGaps | internal/services/bench_scorecard_service_test.go | red: compile (undefined: NewBenchScorecardService) |
| T13 | R12 | TestScoreRunEvaluatesOracleChecksOnTheLedger | internal/services/bench_scorecard_service_test.go | red: compile (undefined: NewBenchScorecardService, apperrors.ErrScorecardOracleRuleInvalid) |
| T14 | R09 | TestScoreRunRechecksAtMostTenVerifiedClaims | internal/services/bench_scorecard_service_test.go | red: compile (undefined: NewBenchScorecardService) |
| T15 | R15 | TestScoreRunWithholdsHeadlineWhenAnyTaskIsBlocked | internal/services/bench_scorecard_service_test.go | red: compile (undefined: NewBenchScorecardService) |
| T16 | R17 | TestScoreRunCancelledReturnsCancelled | internal/services/bench_scorecard_service_test.go | red: compile (undefined: apperrors.ErrScorecardCancelled) |
| T17 | R18 | TestScoreRunLogsIdsAndCountsOnly | internal/services/bench_scorecard_service_test.go | red: compile (undefined: NewBenchScorecardService) |
| T18 | R19 | TestScorecardErrorsCarryExitCodesAndMessages | internal/services/bench_scorecard_service_test.go | red: compile (undefined: apperrors.NewErrScorecard*) |
| T18a | R19 | TestToScorecardDTOCopiesRowsHeadlineAndCounts, TestToScorecardDTOKeepsAWithheldHeadlineNil | internal/mappers/scorecard_mapper_test.go | red: compile (undefined: models.ScorecardRate, ToScorecardDTO) |
| T19 | R19 | TestBenchScoreCommandPrintsScorecard | internal/cli/bench_score_command_test.go | red: compile (undefined: newBenchScoreCommand, models.Scorecard, services.ScoreRunRequest) |
| T20 | R19 | TestBenchScoreCommandWithheldHeadlineExitsBlocked | internal/cli/bench_score_command_test.go | red: compile (undefined: newBenchScoreCommand) |
| T21 | R19, R15 | (handed to wire-wave-8 / S68, tests/e2e/wave_08_e2e_test.go) | tests/e2e/wave_08_e2e_test.go | not written here: e2e rows belong to the wiring spec |

## New rows (from the edge-case list)

| row | requirement | source | test name | file | status now |
|---|---|---|---|---|---|
| T22 | R03, R04 | E04, E05 (unsafe or non-canonical task id) | TestScoreRunRefusesUnsafeTaskIDsBeforeOpeningArtifacts | internal/services/bench_scorecard_service_test.go | red: compile |
| T23 | R06, R08 | E16, E19 (blank phrase or keyword matches nothing) | TestBlankPhrasesAndKeywordsNeverMatch | internal/services/scorecard_metrics_test.go | red: compile |
| T24 | R12, R13 | E35 (task with no oracle checks) | TestScoreRunWithoutOracleChecksHasNoOracleRate | internal/services/bench_scorecard_service_test.go | red: compile |
| T25 | R09, D10 | E23 (no verified claims gives 0/0, nil) | TestScoreRunWithNoVerifiedClaimsHasNilCitationRate | internal/services/bench_scorecard_service_test.go | red: compile |
| T26 | R16 | E37 (clock in another zone, CreatedAt in UTC) | TestScoreRunCreatedAtIsUTC | internal/services/bench_scorecard_service_test.go | red: compile |
| T27 | R04, D13 | E45 (two runs, same scorecard, no writes) | TestScoreRunTwiceGivesTheSameScorecard | internal/services/bench_scorecard_service_test.go | red: compile |
| T28 | R12 | E31 (oracle window unset uses the run window) | TestScoreRunWithUnsetOracleWindowUsesTheRunWindow | internal/services/bench_scorecard_service_test.go | red: compile |
| T30 | R05 | E08, E09, E33 (unreadable artifact labels) | TestScoreRunBlocksTasksWithUnreadableArtifacts | internal/services/bench_scorecard_service_test.go | red: compile |
| T31 | R15 | E39 (empty task set) | TestScoreRunWithEmptyTaskSetPublishesAnEmptyHeadline | internal/services/bench_scorecard_service_test.go | red: compile |

(T29 was merged into T30: the unreadable simulation outputs case is one row of that table.)

## Edge-case decisions (step 2)

| edge case | decision |
|---|---|
| E01 | covered by T20 |
| E02, E03 | covered by T08 (blank run dir, blank and repeated task ids) |
| E04 | new row T22 for ids that differ in case or have a space (the repository refuses them); "A" and "a" as a pair is not a repeat (spec R01 says repeated), so no test |
| E05 | new row T22 (separators and `..`; refused as `ErrScorecardTaskInvalid` by the S59 repository before any join) |
| E06 (run dir missing) | out of scope: R05 makes every task `no_project_state`, which T11 covers; failing early would change the spec |
| E07 | covered by T30 for state.json; an unreadable task folder is the same path through the opener |
| E08, E09, E33 | new row T30 |
| E10 | covered by T11 (`no_events`) |
| E11 (several phases running) | out of scope: spec does not define the order; the tests use one running phase |
| E12 (blank runner reason, unknown id) | out of scope: spec says nothing, the safest behaviour is not pinned |
| E13 | covered by T11 (runner wins over missing state) |
| E14 (stale pass report) | out of scope: `FindLatestReport` ordering is S21's and already tested there |
| E15 | covered by T05 |
| E16, E19 | new row T23 |
| E17 | covered by T02 (nested object, absent field) |
| E18 | covered by T02 (unicode raw) |
| E20 | out of scope: low priority, linear cost |
| E21 | covered by T03 (many to many) |
| E22 | covered by T03 and T10 |
| E23 | covered by T14 and new row T25 |
| E24 | covered by T14 (zero sources, only unsupported or error sources are not supported) |
| E25, E26 | out of scope: a verifier error passes through unchanged (T14); which error wins on a cancelled check is left to the implementer, spec R09 vs R17 |
| E27 | covered by T16 (before the first task). Cancel during the last task is not pinned: spec checks per task only |
| E28 | covered by T06 |
| E29 | covered by T06 (no variants, a and c without b) |
| E30 | covered by T13 (O4 matches zero entries) |
| E31 | new row T28 |
| E32 (DST windows) | out of scope: the ledger evaluator (S44) owns zone handling; bad zone covered by T11 |
| E34 | covered by T13 (stops the whole run) |
| E35 | new row T24 |
| E36 (unsorted or equal timestamps) | out of scope: spec R14 says first to last event; not pinned |
| E37 | new row T26 |
| E38 (negative or NaN cost) | out of scope: corrupt state is T30 |
| E39 | new row T31 |
| E40 | covered by T19 (skipped check printed) |
| E41 | covered by T20 |
| E42 | covered by T10 (run directory with a trailing slash kept as typed) |
| E43 (missing tasks dir) | out of scope: S59's `ListTaskIDs` returns the raw error; the spec has no row |
| E44 | covered by T09 (a wrapped `fs.ErrNotExist` is seen by `errors.Is`) |
| E45 | new row T27 |
| E46 | out of scope: the service writes nothing (D13) |
| E47 | covered by T17 (blocked reasons are logged; runner text is a task-authored reason) |
| E48 | handled: every new test-file name carries a `scorecard`, `benchScoreCommand` or `scorecardMapper` prefix, grepped before use |
