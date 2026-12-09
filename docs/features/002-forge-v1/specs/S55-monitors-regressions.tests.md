# S55 · Monitors and regression capture: test manifest

Written by `feature-tdd` on 2026-12-09. Run:
`go test ./internal/repositories/... ./internal/services/... ./internal/mappers/... ./internal/cli/... -run 'Monitor|Alert|Regression|SuccessRate|Latency|LLMCost|Auth|Drift|Baseline'`

**Why each row is red.** `go test` fails to build `internal/repositories`, `internal/services`, `internal/mappers` and
`internal/cli`. With `go test -gcflags=-e`, every compile error is an undefined S55 contract name, and there are no other
errors. The missing names are §4.1 models (`models.Alert`, `models.MonitorReport`, `models.MonitorCheck`,
`models.RegressionFixture` …), §4.2 repositories, §4.3 service names, §4.4 assets, §4.5 errors and §4.6 DTO, mapper and
command. In Go, one missing name stops the whole test package from compiling, so every Go row below is
"red: compile".

**Second check (scratch copy, not committed, then deleted).** The worktree was copied to the session scratchpad and a
working throwaway version of the §4 contract was added. All 25 Go rows compiled, `go vet` was clean, and every row
passed. The four packages passed in full, and `-race` was clean on the monitor tests. So each row can be satisfied by
the spec's contract, and the only reason it is red now is the missing production code.

First compile error per file:
- `internal/repositories/alert_repository_test.go`: undefined: models.Alert
- `internal/repositories/alert_repository_regressions_test.go`: undefined: models.RegressionFixture
- `internal/services/regression_capture_test.go`: undefined: BuildRegressionFixture
- `internal/services/monitor_checks_test.go`: undefined: models.MonitorCheck
- `internal/services/monitor_service_fakes_test.go`: undefined: MonitorDependencies
- `internal/services/monitor_service_test.go`: undefined: apperrors.ErrNothingDeployed
- `internal/mappers/monitor_mapper_test.go`: undefined: models.MonitorReport
- `internal/cli/monitor_command_test.go`: undefined: models.MonitorReport

**Fakes.** These are named with a `monitor` prefix, as the wave naming rule asks, in place of the spec's
`fakeMonitorJudge` etc. They live in `internal/services/monitor_service_fakes_test.go`:
- `monitorFakeJudge` returns a canned verdict or error. It records each request and how many fixtures and alerts were
  on disk at the time of the call, and it can cancel the context.
- `monitorFakeRunRepository` holds fixed S51 index lines, records, spans and errors.
- `monitorFakeStore` is a memory store that can fail one read path, the n-th fixture write or the n-th alert append,
  and can cancel after the n-th fixture write.

The deployment, intent, report, alert and fixture repositories are the real ones, on `storage.NewMemoryFileStore()`.
The scanner is the real S13 `NewSecretScanner()`. The clock is `testutil.FixedClock()` (2026-11-28T09:00Z), and the
deployment is at 2026-11-20T00:00Z. The fake secret is built at run time (`"sk-" + "ant-" + …`), so no literal key is
in the repo.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R19 (EC50) | TestAlertRepositoryAppendsAndListsAlertsInOrder | internal/repositories/alert_repository_test.go | red: compile (undefined: models.Alert, NewAlertRepository) |
| T02 | R19, E30 (EC50, EC51) | TestAlertRepositoryRejectsCorruptLines | internal/repositories/alert_repository_test.go | red: compile (undefined: apperrors.ErrAlertLogCorrupt, NewAlertRepository) |
| T03 | R20 | TestRegressionFixtureRepositoryRoundTripsAndLists | internal/repositories/alert_repository_regressions_test.go | red: compile (undefined: models.RegressionFixture, NewRegressionFixtureRepository) |
| T04 | R20, E33 | TestRegressionFixtureRepositoryRejectsCorruptFiles | internal/repositories/alert_repository_regressions_test.go | red: compile (undefined: apperrors.ErrRegressionFixtureCorrupt) |
| T05 | R05, E28, E29 (EC41, EC42, EC43) | TestBuildRegressionFixtureCopiesRedactsAndTruncates | internal/services/regression_capture_test.go | red: compile (undefined: BuildRegressionFixture, TruncateUTF8) |
| T06 | R07, E07, E08 (EC17, EC18) | TestCheckSuccessRateNeedsVolumeAndTripsBelowMinimum | internal/services/monitor_checks_test.go | red: compile (undefined: CheckSuccessRate, DefaultMonitorThresholds) |
| T07 | R08, E10, E11 (EC19, EC20, EC21) | TestCheckLatencyUsesNearestRankP95 | internal/services/monitor_checks_test.go | red: compile (undefined: CheckLatency, PercentileNearestRank) |
| T08 | R09, E12, E13 (EC22, EC23, EC24, EC28) | TestCheckLLMCostComparesMonthToDateAndProjection | internal/services/monitor_checks_test.go | red: compile (undefined: CheckLLMCost) |
| T09 | R10, E16, E17, Q01 (EC29–EC32) | TestCheckAuthComparesLatestAuthFailureWithLatestSuccess | internal/services/monitor_checks_test.go | red: compile (undefined: CheckAuth, IsAuthFailureErrorCode) |
| T10 | R11, R13, E19–E24 (EC34, EC36, EC37, EC38) | TestBaselineAndDriftScoringFailClosed | internal/services/monitor_checks_test.go | red: compile (undefined: BaselinePassRate, ScoreDriftVerdict, CheckJudgeDrift) |
| T11 | R01, R02, E01, E02, E03 (EC02–EC05) | TestCheckMonitorsReturnsInputErrorsAndWritesNothing | internal/services/monitor_service_test.go | red: compile (undefined: NewMonitorService, apperrors.ErrNothingDeployed) |
| T12 | R03, R18, E04, E05, E06 (EC06, EC08, EC09, EC11) | TestCheckMonitorsReadsRunsSinceDeployAndReportsChecksInOrder | internal/services/monitor_service_test.go | red: compile (undefined: NewMonitorService, models.MonitorCheck) |
| T13 | R04, R06, E25, E26, E27 (EC43–EC48) | TestCheckMonitorsCapturesFixturesBeforeAnyCheckOrAlert | internal/services/monitor_service_test.go | red: compile (undefined: apperrors.ErrSavingRegressionFixture, repositories.NewRegressionFixtureRepository) |
| T14 | R11, R12, R13, E18, E21, E24, E28, D05, D09 (EC33, EC35, EC40) | TestCheckMonitorsJudgesSampledOutputsInIsolation | internal/services/monitor_service_test.go | red: compile (undefined: assets.MonitorDriftRubricMarkdown, assets.MonitorDriftVerdictSchemaJSON) |
| T15 | R14, R15, E09, E30, D08 (EC49, EC52, EC53, EC62) | TestCheckMonitorsWritesEachAlertKeyOnce | internal/services/monitor_service_test.go | red: compile (undefined: models.Alert, apperrors.ErrAlertLogCorrupt) |
| T16 | R16, E07, E13 (EC15) | TestCheckMonitorsReturnsTrippedErrorOnlyForTrippedChecks | internal/services/monitor_service_test.go | red: compile (undefined: apperrors.ErrMonitorTripped) |
| T17 | R17, E31 (EC39, EC54) | TestCheckMonitorsStopsOnCancellation | internal/services/monitor_service_test.go | red: compile (undefined: NewMonitorService) |
| T18 | R22, E32, D04 (EC55, EC56) | TestNewMonitorServiceRejectsMissingDependenciesAndBadThresholds | internal/services/monitor_service_test.go | red: compile (undefined: apperrors.ErrMonitorMisconfigured, MonitorThresholds, MonitorDependencies) |
| T19 | R21 (EC59) | TestToMonitorReportDTOMapsChecksAndTripped | internal/mappers/monitor_mapper_test.go | red: compile (undefined: ToMonitorReportDTO, dtos.MonitorReportDTO) |
| T20 | R21, §4.6 (EC57, EC58, EC60) | TestMonitorCommandPrintsReportAndReturnsTrippedError | internal/cli/monitor_command_test.go | red: compile (undefined: newMonitorCommand, apperrors.NewErrMonitorTripped) |
| T21 | R01, R16, R21 | (e2e) TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun | tests/e2e/wave_07_e2e_test.go | not written here: e2e is handed to wire-wave-7 (S61), as `.claude/rules/testing.md` says. Hand-over note: run it with a `FORGE_DIR` temp folder whose path has a space (EC61), and byte-compare `alerts.jsonl` before and after the second call (EC62) |
| T22 | R03 (EC07) · new | TestCheckMonitorsReturnsLoadingErrorWhenTheRunIndexFails | internal/services/monitor_service_test.go | red: compile (undefined: NewMonitorService) |
| T23 | R03, D10 (EC10, EC12) · new | TestCheckMonitorsOrdersRunsByStartThenRunIDAndKeepsTheLastLine | internal/services/monitor_service_test.go | red: compile (undefined: NewMonitorService) |
| T24 | R20, §4.2 (EC13) · new | TestRegressionFixtureRepositoryRefusesUnsafeRunIDs | internal/repositories/alert_repository_regressions_test.go | red: compile (undefined: NewRegressionFixtureRepository) |
| T25 | R09, E14, E15, D10 (EC25, EC26, EC27) · new | TestCheckMonitorsSumsLLMCostOfThisMonthSinceDeploy | internal/services/monitor_service_test.go | red: compile (undefined: NewMonitorService) |
| T26 | §4.3 Logging, D09 (EC65) · new | TestCheckMonitorsLogsChecksButNoProductionText | internal/services/monitor_service_test.go | red: compile (undefined: NewMonitorService) |

No row is green before the build. 25 Go rows are red. T21 is an e2e row handed to S61 (wire-wave-7) and is not
written by this spec.

## Edge cases from edge-case-finder, verified into the plan

The finder's ids are renamed EC01 to EC65 here, so they don't clash with the spec's own §6 ids E01 to E33.

| id | edge case | decision |
|---|---|---|
| EC01 | no `deploy/deployment.json` | covered by T11 (E01) |
| EC02 | status `undeployed`, `building` or blank | covered by T11: `building` and blank cases added to its table |
| EC03 | intent missing, corrupt, or old schema | covered by T11: corrupt and unreadable intent are ErrLoadingMonitorInput (exit 1) |
| EC04 | `FindDeployment` I/O error | covered by T11: "deployment unreadable" case (exit 1, the disk error is kept) |
| EC05 | `deployment.json` is corrupt JSON | covered by T11: "deployment corrupt" case (ErrLoadingMonitorInput wrapping the S51 error) |
| EC06 | zero runs since deploy | covered by T12 (E04) |
| EC07 | `runs.jsonl` read error or corrupt line | new row T22 (exit 1, nothing written). A missing or empty index is zero runs (T12) |
| EC08 | a run with several index lines | covered by T12 (E05) |
| EC09 | `running` or `waiting_approval` runs | covered by T12: a running run is counted in `RunsSinceDeploy` but kept out of the window |
| EC10 | equal `StartedAt`; a run exactly at `DeployedAt` | new row T23 (ties are ordered by run id; a run at `DeployedAt` counts, as D10 says) |
| EC11 | runs before `DeployedAt` | covered by T12 (E06) |
| EC12 | a run's lines are out of time order | new row T23 (the last line in file order wins) |
| EC13 | empty run id, or one with `/`, `..` or `\` | new row T24: the repository refuses it before writing (decision below) |
| EC14 | unicode or very long run ids | out of scope: S51 makes run ids as `run-<UTC stamp>-<6 hex>`. A file-name error from the store is still ErrSavingRegressionFixture (T13, R06) |
| EC15 | 4 finished, 2 failed | covered by T16 (E07) and T06 |
| EC16 | 18/20 | covered by T06 and T15 |
| EC17 | exactly 19/20, more than 20 runs | covered by T06 |
| EC18 | thresholds set by the caller | covered by T06: a window of 5 set by the caller. Range edges are in T18 |
| EC19 | zero duration, nil `FinishedAt`, too few valid durations | covered by T07: cases added for each |
| EC20 | p95 exactly 0.8 × timeout, timeout ≤ 0 | covered by T07 |
| EC21 | nearest rank with 5 and 20 values, and duplicates | covered by T07's `PercentileNearestRank` table |
| EC22 | $15.01, and $3 on day 3 | covered by T08 |
| EC23 | exactly the budget, exactly 80%, exactly the projection | covered by T08: exactly the budget warns, exactly 80% is ok. "Exactly the projection" is not pinned, because whether it is exact depends on the order of the float operations |
| EC24 | first hour of the month | covered by T08 (00:00 and 00:30 on Dec 1) |
| EC25 | a run started in the previous month, or this month but before `DeployedAt` | new row T25 |
| EC26 | span cost negative, NaN or Inf | new row T25 (E14 at service level, Inf added) |
| EC27 | an unreadable span file during the cost sum; a cancel during span reads | E15 is in new row T25. A cancel during span reads is out of scope: R17 names only three cancel points, and span reads are local file reads |
| EC28 | budget 0, negative or missing | covered by T08 (a missing budget decodes as 0) |
| EC29 | auth failure newer or older than the last success | covered by T09 |
| EC30 | only failures, only successes, a tie | covered by T09: cases added. A tie is `ok`, because `tripped` needs the failure to be strictly newer |
| EC31 | which time is used when `FinishedAt` is nil | covered by T09: `StartedAt` is used (decision below) |
| EC32 | error-code case, whitespace, `connector_error` | covered by T09's `IsAuthFailureErrorCode` table |
| EC33 | no report, no L4 layer, no decided criterion | covered by T10 and T14 |
| EC34 | float noise, and baselines of 0.0 and 1.0 | covered by T10: 0.92 → 0.82 is `ok`; cases for baselines 1.0 and 0.0 added |
| EC35 | no succeeded run, a run with no spans, empty output | covered by T14: a run with no spans is skipped; no sample means `unknown` and no call |
| EC36 | all-unknown verdict, duplicates, omitted criteria | covered by T10's `ScoreDriftVerdict` table |
| EC37 | judge fails, verdict not JSON, extra keys | covered by T10 and T14 |
| EC38 | judge fell back | covered by T10 and T14 |
| EC39 | a judge error that is a cancel | covered by T17: "the judge call is cancelled" case |
| EC40 | secrets and 40 KiB multi-byte outputs | covered by T05 and T14 |
| EC41 | `TruncateUTF8` with limit 0 and cuts inside a rune | covered by T05's table. Invalid UTF-8 input is not pinned: outputs come from JSON lines decoded by S51 |
| EC42 | failed run without a runtime record | covered by T05 and T13 |
| EC43 | a failed run's trace is missing or corrupt | covered: missing trace gives `spans: []` (T05). Corrupt or unreadable trace is ErrLoadingMonitorInput (T13, R06) |
| EC44 | a fixture already exists | covered by T13 (E25) |
| EC45 | an existing fixture is corrupt | covered by T13: CheckMonitors stops with exit 1, no alert (decision below) |
| EC46 | 25 failed runs | covered by T13 (E26) |
| EC47 | crash between the fixture save and the alerts | covered by T13: an existing fixture without its alert key gets the alert |
| EC48 | disk full on the 2nd fixture; no `.tmp` left | E27 is covered by T13. `.tmp` cleanup is out of scope: it is owned and tested by `LocalFileStore.WriteFile` (internal/storage) |
| EC49 | the append fails after some alerts were written | covered by T15: "a partial alert write heals on the next call" |
| EC50 | corrupt lines; trailing newline; very long line | covered by T01 (130 KB line, trailing newline) and T02 |
| EC51 | truncated last line | covered by T02 (ErrAlertLogCorrupt on that line). Repairing the file is out of scope: the user removes the bad line by hand. Recorded below |
| EC52 | key date in UTC under a non-UTC clock | covered by T15: "the key date is the UTC date" |
| EC53 | the same check trips again the same day after recovering | covered by T15 (E09): no second alert that day. This is the D08 behaviour, recorded below |
| EC54 | cancelled before the first load | covered by T17: "cancelled before any fixture save" and "cancelled before the judge call" |
| EC55 | nil Clock or Logger; NaN thresholds | covered by T18 |
| EC56 | empty `JudgeModel`, zero `RunTimeout` | covered by T18: "zero settings are accepted" (decision below) |
| EC57 | an extra argument or an unknown flag | covered by T20 (extra argument is exit 2) |
| EC58 | tripped with `--json` | covered by T20: "json, tripped" |
| EC59 | nil slices in the DTO | covered by T19 |
| EC60 | exact text format; `unknown` shows its message | covered by T20 (byte-exact §4.6 text and the unknown line) |
| EC61 | `FORGE_DIR` with spaces | handed to T21 (e2e, S61), see the note in the T21 row |
| EC62 | running the command twice | covered by T15 (byte-equal alerts.jsonl) and handed to T21 |
| EC63 | two `forge monitor` calls at once | out of scope: v1 has no lock around read-then-append, so a duplicate alert is possible and accepted. Recorded below |
| EC64 | runs started after `now` | out of scope: the spec sets no upper bound and none is applied. Not pinned |
| EC65 | logs must not leak reasons, outputs or secrets | new row T26 |

## Choices the tests pin (open in the spec; returned as D?? decisions)
- `SaveRegressionFixture` refuses a run id that is empty, `.`, `..`, or holds `/` or `\`, and writes nothing (T24).
  The service wraps that error as ErrSavingRegressionFixture (R06).
- `RunsSinceDeploy` counts every distinct run id kept by R03, whatever its final status, so running runs count too (T12).
- The auth check orders runs by `StartedAt`, like R03. Its value (`unauthorized at …`) and the `credentials worked at …`
  message show `StartedAt`, which matches the §4.1 example alert. Equal start times give `ok` (T09).
- A corrupt existing fixture stops `CheckMonitors` with exit 1, and ErrRegressionFixtureCorrupt is reachable with
  `errors.As` (T13). A failed run with no trace file gets a fixture with `spans: []` (T05).
- A corrupt or unreadable deployment, intent or run index is ErrLoadingMonitorInput (exit 1) wrapping the cause (T11, T22).
- A judge error caused by a cancel, and a cancel after the judge answered but before the alerts, are ErrMonitorCancelled (T17).
- Drift takes the last 5 succeeded runs and skips those with no span; it does not reach back for more (T14).
  A duplicated (run, criterion) pair counts once. A verdict value other than pass, fail or unknown is a decode error (T10).
- Threshold comparisons tolerate float noise: a drop of exactly 0.10 (0.92 → 0.82) is `ok` (T10). Cost exactly at
  the budget warns, and cost at exactly 80% is `ok` (T08).
- `TruncateUTF8(text, 0)` on non-empty text is just `…[truncated]` (T05). `PercentileNearestRank` of no values is 0 (T07).
- `ErrMonitorMisconfigured.Setting` is the Go field name. NaN thresholds are refused. `MonitorSettings` is not checked
  at construction: a `RunTimeout` ≤ 0 makes latency `unknown` at run time (R08), and `JudgeModel` is passed through (T18).
- `forge monitor <arg>` is ErrInvalidInput (exit 2), like `forge build` and `forge design` (T20). Each text check line is
  `"  %-12s  %-7s  %-34s  %s"`, which reproduces §4.6 byte for byte.
- The judge_drift source is `verify report <created_at as RFC 3339 UTC>` (T12, T14). The alert key date and `CheckedAt` are UTC (T15).
- Accepted limits that are not fixed in v1: a truncated last line of `alerts.jsonl` blocks `forge monitor` until a
  person fixes it (EC51); a re-trip after recovery on the same UTC day is silent (EC53, D08); concurrent calls may write
  a duplicate alert (EC63).
