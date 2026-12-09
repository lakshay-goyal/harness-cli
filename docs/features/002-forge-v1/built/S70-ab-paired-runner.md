# S70 · A/B paired runner and ship rule (`forge bench ab`): what was built

S70 adds the paired A/B comparison of two Forge builds on ForgeBench (PRD §11.3). Both binaries are first checked
with `<binary> version` (30 s, exit 9 when broken). The tasks are loaded once with S67's `LoadBenchTasks` and sorted
by id. Each task becomes one pair. Even pairs run the baseline first and odd pairs the candidate first, with no
randomness. Each arm of each pair is its own one-task S67 `RunTasks` call (label `ab-baseline` / `ab-candidate`,
parallelism 1). At most `--workers` pairs run at once through `services.RunBounded`.

Any arm that is not `completed` blocks its pair. The verdict is then `no_headline`, with no metrics and exit 6. When
every arm completed, each arm's one-task run is scored with S66's `ScoreRun` and the two headlines are built with
`BuildScorecardHeadline`. The ship rule then compares the 14 headline metrics with zero tolerance (only 1e-9 float
rounding is absorbed). The result goes to `<out>/ab/<run-id>/ab_result.json`, always as the last file.

`newBenchABCommand` exists but is **not wired yet**. `internal/app/app.go` and `internal/cli/root_command.go` are
unchanged. S71 (wire-wave-9) builds the service, adds `ab` under S67's `newBenchCommand` and writes e2e row T31.

## Commands
| command | flags | exit codes |
|---|---|---|
| `forge bench ab` | `--baseline <binary>` and `--candidate <binary>` (required, checked by `Validate`), `--tasks dir` (embedded), `--filter text` (all), `--out dir` (`.forge-bench`), `--task-timeout dur` (30m), `--workers n` (1, 1–8), `--json` | 0 ship · 1 save, scoring or run-id failure · 2 bad input, bad flag value, positional argument, invalid task or S67 option refusal · 3 no task matches · 6 must not ship or no headline · 9 arm binary unavailable · 10 cancelled |

The summary goes to stdout whenever a result comes back, including before an exit 6, 10 or scoring-failure error.
The metric table is left out when `headline` is null:
```
A/B run run-20261128T090000-a1b2c3: 2 pairs (baseline first in 1, candidate first in 1)
baseline:  /opt/forge-0.9.0/forge (forge 0.9.0)
candidate: /work/bin/forge (forge 0.10.0-dev)
pair  task            first      baseline     candidate
0     email-outreach  baseline   completed    completed
1     job-search      candidate  completed    completed
metric                     baseline  candidate  status
false_pass_rate            0.0000    0.0000     unchanged
verified_rate              0.5000    1.0000     improved
Verdict: ship
Result: .forge-bench/ab/run-20261128T090000-a1b2c3/ab_result.json
```
`--json` prints `dtos.ABResultDTO` as indented JSON instead and keeps the same exit code.

## Files by layer
| layer | files |
|---|---|
| errors | `internal/apperrors/ab_paired_runner_errors.go`: `ErrCandidateMustNotShip`, `ErrABNoHeadline`, `ErrBenchArmUnavailable`, `ErrBenchABScoringFailed`, `ErrBenchABCancelled`, `ErrSavingABResult`, `ErrPreparingABRun` |
| model | `internal/models/ab_result.go` |
| request | `internal/requests/bench_ab_request.go` (`BenchABRequest.Validate`, `DefaultBenchABWorkers`) |
| repository | `internal/repositories/ab_result_repository.go` (`ABResultRepository`, `NewABResultRepository`, `ABResultPath`) |
| service | `internal/services/bench_ab_service.go` (the `RunAB` story and its plumbing), `bench_ab_service_guards.go` (version answered, tasks selected, arm classification, blocked pairs, verdict marking), `counterbalance.go` (`PlanPairs`, `ArmOrder`, `CountFirstArms`), `ship_rule.go` (`HeadlineMetrics`, `EvaluateShipRule`) |
| dto / mapper | `internal/dtos/ab_result_dto.go`, `internal/mappers/ab_result_mapper.go` (`ToABResultDTO`) |
| cli | `internal/cli/bench_ab_command.go` (`newBenchABCommand`, text and JSON printing) |

The spec's `bench_ab_service_pairs.go` and `bench_ab_service_scoring.go` are merged into `bench_ab_service.go` and
its guards file, as the beginner-first rule (D39) requires.

## Rules
- Order: `Validate` → baseline preflight → candidate preflight (`LookPath` → `filepath.Abs` → `version`, first stdout
  line trimmed and cut to 200 bytes; not found / could not run / timed out / exit ≠ 0 / blank → exit 9; a cancel
  during `version` → `ErrBenchABCancelled` with no run id, exit 10, nothing written) →
  `LoadBenchTasks` (errors unchanged; an empty list → `ErrNoBenchTasks`, exit 3) → run id (`NewLiveRunID`, failure
  → exit 1) → pairs. Nothing is written before the pairs run.
- Each arm's status comes from the one task of the returned run. If no run came back, the run does not hold exactly
  one task, it names another task, or the task is not completed, the arm is `error_infra`. Its reason is S67's infra
  reason, else the error text, else `task status <s>`. S67's `ErrBenchTasksInfraFailed` is expected and is not an
  A/B error.
- When the context is cancelled, an arm whose runner said "cancelled" is `not_run` with reason `cancelled`, and so
  is any arm that never started. The verdict is `cancelled` (exit 10).
- If S67 returns `ErrInvalidInput` for any arm, that error is returned (exit 2) after the started pairs return, and
  no result is saved.
- Verdict order: cancelled › any arm not completed (`no_headline`, one reason per blocked pair, in pair order:
  `pair <i> (<task>) blocked: <arm> <status>: <reason>`) › scoring (baseline then candidate per pair; the first
  `ScoreRun` error gives `no_headline` with `scoring <arm> of pair <i> failed: <err>`, exit 1; an `infra_blocked` row
  or a missing row blocks the pair, exit 6) › ship rule.
- Ship rule: the metrics are compared in §4.5 table order. A NaN or infinite value counts as regressed and is stored
  as unavailable and 0. A missing baseline value gives `not_compared`. A missing candidate value counts as regressed,
  and this includes `false_pass_rate`. A value worse by more than 1e-9 counts as regressed, better by more than 1e-9
  as improved, and anything in between as unchanged. The verdict is `ship` only when nothing regressed.
- The log names the run id, the pair count, each finished arm (task id, arm, status, reason cut to 200 bytes) and the
  verdict. Task requests and persona text are never logged. Every failure is logged once, cut to 200 bytes: the
  errors S67's `LoadBenchTasks` and `RunTasks` return are logged by S67 only, not again by the A/B run.
- When the save fails, `ErrSavingABResult` (exit 1) is returned **without** a result, because the printed path would
  point at nothing. The arm folders stay on disk.

## Data on disk
Under the project folder:
- `<out>/ab/<run-id>/ab_result.json`: schema_version 1, indented JSON ending in a newline, written atomically
  through the FileStore.
- Each arm's own S67 run folder: `<out>/runs/<bench-run-id>/<task-id>/…`.

## How to try it
```
go test ./internal/services/ -run 'TestRunAB|TestArmOrder|TestPlanPairs|TestEvaluateShipRule|TestHeadlineMetrics'
go test -race ./internal/services/ -run 'TestRunAB'
go test ./internal/requests/ ./internal/repositories/ ./internal/mappers/ ./internal/apperrors/ -run 'BenchAB|ABResult|AB'
go test ./internal/cli/ -run TestBenchAB
```
After S71 wires it: `forge bench ab --baseline ./old/forge --candidate ./bin/forge --filter email --workers 2`.
