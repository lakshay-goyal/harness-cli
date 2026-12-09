# S70 · A/B paired runner and ship rule — test manifest

Written by `feature-tdd` (steps 2–7) on 2026-12-09, from spec §7 (T01–T31) plus the new rows T32–T38 that came out of the
edge-case review. Each test has its row id in a comment above it. Fakes live in the test files and carry the
domain prefix (`benchAB…`, `shipRuleTest…`, `abResultTest…`, `abResultMapper…`, `benchABCommand…`,
`benchABRequestTest…`, `abPairedRunnerTest…`), so they cannot clash with other wave-9 specs.

Status was measured on branch `feature/002-S70-ab-paired-runner` before any production change. Each of the six
packages fails to compile because the S70 types are missing, so every row in that package is red. The test code was
also type-checked and vetted against throwaway stubs with the §4 signatures, in a scratch copy outside the worktree.
There, every row failed by assertion and none panicked; T02 passed only because the stub `Validate` returns nil.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 (E01, E02, N01, N03, N04) | TestBenchABRequestValidateRejectsEachBrokenRule | internal/requests/bench_ab_request_test.go | red: compile (undefined: BenchABRequest) |
| T02 | R01 (E08) | TestBenchABRequestValidateAcceptsSamePathForBothArms | internal/requests/bench_ab_request_test.go | red: compile (undefined: BenchABRequest) |
| T03 | R04 | TestArmOrderAlternatesByPairIndex | internal/services/counterbalance_test.go | red: compile (undefined: ArmOrder; package also misses requests.BenchABRequest) |
| T04 | R04 (E11, E12) | TestPlanPairsCountsFirstArmsForOneTwoAndFiveTasks | internal/services/counterbalance_test.go | red: compile (undefined: PlanPairs, CountFirstArms) |
| T05 | R10 (E20, E21, N45) | TestEvaluateShipRuleComparesByDirection | internal/services/ship_rule_test.go | red: compile (undefined: EvaluateShipRule, ShipRuleOutcome) |
| T06 | R11 (E18, E19) | TestEvaluateShipRuleHoldsFalsePassAtOrBelowBaseline | internal/services/ship_rule_test.go | red: compile (undefined: EvaluateShipRule) |
| T07 | R12 (E17, E22, N42, N47) | TestEvaluateShipRuleFailsClosedOnMissingOrNonNumberValues, TestEvaluateShipRuleMarksNonNumberValueUnavailable | internal/services/ship_rule_test.go | red: compile (undefined: EvaluateShipRule, models.ABMetricComparison) |
| T08 | R10, R13 | TestHeadlineMetricsListsTableInOrder | internal/services/ship_rule_test.go | red: compile (undefined: HeadlineMetrics, models.MetricDirection*) |
| T09 | R14 | TestSaveABResultWritesIndentedJSONAtABRunPath | internal/repositories/ab_result_repository_test.go | red: compile (undefined: models.ABResult, NewABResultRepository) |
| T10 | R15 | TestSaveABResultOnFailingStoreReturnsError | internal/repositories/ab_result_repository_test.go | red: compile (undefined: NewABResultRepository) |
| T11 | R02 (E03–E06, N09, N11, N13, N15) | TestRunABWithBrokenArmBinaryReturnsArmUnavailable | internal/services/bench_ab_service_test.go | red: compile (undefined: requests.BenchABRequest, NewBenchABService, apperrors.ErrBenchArmUnavailable) |
| T12 | R02 (E07, E28, N08) | TestRunABResolvesBareBinaryNameToAbsolutePath | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T13 | R03 (E09, E10) | TestRunABPassesLoadBenchTasksErrorsThrough | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T14 | R21 (E26, N06, N29, N30) | TestRunABWhenRunTasksRejectsOptionsReturnsInvalidInput | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T15 | R03, R04, R05, R06 (D13, N19) | TestRunABRunsBothArmsOfEachPairInCounterbalancedOrder | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService, models.ABPair) |
| T16 | R06 (D10, E25, N37) | TestRunABWithMoreWorkersThanPairsProducesSamePairs | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService); also run with `-race` |
| T17 | R07, R08 (E13, E14, N27, N32, N38) | TestRunABWithInfraBlockedPairReturnsNoHeadline | internal/services/bench_ab_service_test.go | red: compile (undefined: apperrors.ErrABNoHeadline) |
| T18 | R09, R13, R14 | TestRunABWithNoRegressionShips | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T19 | R13 | TestRunABWithRegressedMetricReturnsMustNotShip | internal/services/bench_ab_service_test.go | red: compile (undefined: apperrors.ErrCandidateMustNotShip) |
| T20 | R09, R17 (E15, E16, N40) | TestRunABWhenScoringFailsOrBlocksSavesNoHeadline | internal/services/bench_ab_service_test.go | red: compile (undefined: apperrors.ErrBenchABScoringFailed) |
| T21 | R16 (E23, N35) | TestRunABCancelledMidRunMarksUnstartedArmsNotRun | internal/services/bench_ab_service_test.go | red: compile (undefined: apperrors.ErrBenchABCancelled, models.ABArmStatusNotRun) |
| T22 | R15 (E24, N24, N25, N26) | TestRunABWhenSavingFailsReturnsSavingError | internal/services/bench_ab_service_test.go | red: compile (undefined: apperrors.ErrSavingABResult) |
| T23 | R14 | TestRunABWritesResultLastAfterEveryArm | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T24 | R18 (E28, N51) | TestRunABLogsStartArmsAndVerdictWithoutTaskText | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T25 | R20 (N52) | TestToABResultDTOCopiesFieldsAndEmptySlices | internal/mappers/ab_result_mapper_test.go | red: compile (undefined: models.ABResult, ToABResultDTO) |
| T26 | R19 (D01, N54) | TestBenchABCommandPrintsSummaryAndExitsZeroOnShip | internal/cli/bench_ab_command_test.go | red: compile (undefined: models.ABResult, newBenchABCommand) |
| T27 | R19 (D06, N55) | TestBenchABCommandPrintsSummaryThenErrorOnMustNotShip | internal/cli/bench_ab_command_test.go | red: compile (undefined: newBenchABCommand, apperrors.NewErrCandidateMustNotShip) |
| T28 | R20 (E27, N52) | TestBenchABCommandWithJSONPrintsDTO | internal/cli/bench_ab_command_test.go | red: compile (undefined: dtos.ABResultDTO) |
| T29 | R01 (E01, E02, N01) | TestBenchABCommandWithoutBaselineReturnsInvalidInput | internal/cli/bench_ab_command_test.go | red: compile (undefined: newBenchABCommand) |
| T30 | R08, R13 (§4.8, N56) | TestABErrorsHaveExitCodesAndMessages, TestABNoHeadlineErrorWithTwoBlockedPairsUsesThePlural | internal/apperrors/ab_paired_runner_errors_test.go | red: compile (undefined: NewErrCandidateMustNotShip …) |
| T31 | R02, R08, R13 | TestBenchABWithTwoScriptedBuildsShipsAndWithBrokenCandidateExits9 | tests/e2e/wave_09_e2e_test.go | not written here: e2e, handed to wire-wave-9 (S71) per spec §7 and testing.md |
| T32 | R01 (N02) | TestBenchABRequestValidateCountsPathLengthInBytes | internal/requests/bench_ab_request_test.go | red: compile (undefined: BenchABRequest) |
| T33 | R14 (N20) | TestABResultPathJoinsSlashPathUnderOutputDirectory | internal/repositories/ab_result_repository_test.go | red: compile (undefined: ABResultPath) |
| T34 | R02 (N14) | TestRunABWithCancelledContextStopsBeforeAnyTask | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T35 | R03, D03 (N16) | TestRunABWithNoTasksLoadedReturnsNoBenchTasks | internal/services/bench_ab_service_test.go | red: compile (undefined: NewBenchABService) |
| T36 | §4.4 step 3 (N23) | TestRunABWhenRunIDCannotBeMadeReturnsPreparingError | internal/services/bench_ab_service_test.go | red: compile (undefined: apperrors.ErrPreparingABRun) |
| T37 | R19 (N53) | TestBenchABCommandWithErrorAndNoResultPrintsOnlyTheError | internal/cli/bench_ab_command_test.go | red: compile (undefined: newBenchABCommand, apperrors.NewErrBenchArmUnavailable) |
| T38 | R01, §4.7 exit 2 (N05, N07) | TestBenchABCommandWithBadWorkersValueOrArgumentsExitsInvalidInput | internal/cli/bench_ab_command_test.go | red: compile (undefined: newBenchABCommand) |

## Edge cases from the review (not in spec §7) and where they went

| edge | decision | where |
|---|---|---|
| N01 whitespace-only path | covered by an existing row (extra cases added) | T01, T29 |
| N02 4096/4097 bytes, multibyte | new row | T32 |
| N03 NUL byte, N04 both broken | covered | T01 |
| N05 non-integer `--workers` | new row: a flag parse error is exit 2, not Cobra's plain exit 1 | T38 |
| N06 bad `--task-timeout`, preflight before option check | covered: a bad duration flag is refused by T38; a bad value is rejected by S67's guard inside `RunTasks`, which follows the same path as T14 (R21). Exit 9 before exit 2 follows from step order (R02) | T14, T38 |
| N07 positional arguments | new row (exit 2) | T38 |
| N08 relative path, spaces | covered by an existing row (relative subtest added) | T12 |
| N09 directory or no exec bit | covered: `Run` error gives exit 9 | T11 |
| N10 `filepath.Abs` fails (`os.Getwd` error) | out of scope: a test cannot make `os.Getwd` fail without deleting the test's own current directory, which would affect other tests running in parallel. The builder should still give it an `ErrBenchArmUnavailable` reason | — |
| N11 blank first line | covered (case added) | T11 |
| N12 200-byte cut splits a rune | out of scope: the spec rule is bytes, and `encoding/json` replaces invalid UTF-8, so the save never fails | — |
| N13 exit -1 (signal) | covered (case added) | T11 |
| N14 context cancelled before the preflight | new row | T34 |
| N15 arm order of the preflight | covered | T11 |
| N16 empty task list with no error | new row (fail closed, exit 3) | T35 |
| N17 duplicate or odd task ids | out of scope: S67's `guardBenchTaskList` already refuses duplicate ids and ids that break the pattern, in both `LoadBenchTasks` and `RunTasks` | — |
| N18 byte-order versus locale sort | covered: T15 sorts c,a,b. S67's id pattern allows only lowercase ids, so case differences cannot happen | T15 |
| N19 task folder with spaces | covered: the fixture folder is `my tasks` | T15, T18 |
| N20 output folder with spaces or `./` | new row | T33 |
| N21 same run id saved twice | out of scope: `FileStore` has no exclusive create (the same open item as CROSS-SPEC S21). Production uses `crypto/rand` | — |
| N22 running the command twice | out of scope: the same reason as N21. The fixed random source collides only in tests | — |
| N23 random source empty | new row | T36 |
| N24 atomic save | covered: inherited from `LocalFileStore.WriteFile`. The error path is T22 | T22 |
| N25, N26 save fails after any verdict | covered (table: ship, must_not_ship, no_headline) | T22 |
| N27 wrong task id in the run | covered (case added): `error_infra`, fail closed | T17 |
| N28 empty `RunID` or `TaskFolder` | out of scope: S67 always sets the run id before it starts a task (run.json is saved first) | — |
| N29, N30 `ErrInvalidInput` on a later arm or pair | covered (cases added) | T14 |
| N31 unrelated error with a completed run | out of scope: R07 says the task status decides. S67 returns a run only with `ErrBenchTasksInfraFailed`, `ErrBenchRunCancelled` or `ErrSavingBenchRun` | — |
| N32 task `cancelled` while the context is live | covered (case added): `error_infra` | T17 |
| N33, N34 cancel after the arms finish or during scoring | out of scope: §4.4 step 6 fixes the order (`ctx.Err()` is checked first, so the verdict is `cancelled`). A scoring error after that is R17 | — |
| N35 parallel cancel, `Order` of `not_run` arms | covered (Order is asserted on every pair) | T21 |
| N36 `ErrNilTask` | out of scope: the service builds every closure, so none is nil. Slots of unstarted pairs hold `ctx.Err()`, which R16 handles | T21 |
| N37 race with workers above 1 | covered | T16 (`-race`) |
| N38 blocked pairs listed in index order | covered (subtest added) | T17 |
| N39 `ScoreRun` gives zero, several or wrong rows | out of scope: S66 with `TaskIDs: [id]` returns exactly that row or an error | — |
| N40 both arms blocked | covered: the reason names the pair | T20 |
| N41 several `ScoreRun` failures | covered: scoring is sequential (§4.4 step 6), so the first failure is named | T20 |
| N42 NaN in the baseline | covered (case added): regressed, per the first row of the §4.5 case table | T07 |
| N43 false-pass improves while another metric regresses | covered | T08, T19 |
| N44 every metric unavailable in both arms | out of scope: the four cost and wall metrics are plain floats and always available, so at least four metrics are always compared | — |
| N45 exactly 1e-9 | covered (cases added) | T05 |
| N46 tiny-value `%.4f` reason | covered: the status is still regressed. The text format is fixed by §4.5 | T05 |
| N47, N48 NaN inside `ScorecardHeadline` | covered for the comparisons (T07). The embedded headlines come from S66 JSON and integer ratios, which cannot hold NaN | T07 |
| N49 UTC timestamps | covered: `StartedAt` equals the UTC fixed clock | T18 |
| N50 S67 run ids collide in the same second | out of scope: S67's concern (3 random bytes per run id) | — |
| N51 rune cut in logs | covered: 200-byte cut (T24). A rune cut is out of scope for the same reason as N12 | T24 |
| N52 `--json` with null or nil lists | covered | T25, T28 |
| N53 nil result with an error | new row | T37 |
| N54 `n/a` and alignment | covered (subtest added; exact §4.7 text) | T26 |
| N55 every exit code printed once | covered | T27, T28, T29, T37, T38, T30 |
| N56 singular `1 metric` | covered (case added) | T30 |
