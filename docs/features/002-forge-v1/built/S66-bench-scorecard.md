# S66 built: ForgeBench scorecard

`forge bench score <run-dir>` turns the artifacts of one ForgeBench run into the PRD §11.2 scorecard. Scoring only
reads: it writes nothing into the run directory. If any task is blocked by infrastructure, no headline is printed
(fail-closed, PRD §11.3) and the command exits 7 after printing the task rows.

## What was built
- `BenchScorecardService.ScoreRun(ctx, ScoreRunRequest)`: validate, resolve task ids, score each task, build the headline, log.
- `newBenchScoreCommand(service)` with `--tasks dir`, `--task id` (repeatable), `--skip-citation-check`.
  It is **not wired** into `root_command.go` or `app.go`: S68 (wire wave 8) does that, as spec §8 says, and adds T21.

## Files by layer
| layer | file | what |
|---|---|---|
| model | `internal/models/scorecard.go` | `Scorecard`, `ScorecardTask`, `ScorecardRate`, `ScorecardHeadline`, consts |
| errors | `internal/apperrors/bench_scorecard_errors.go` | six typed errors (exit 7, 3, 2, 2, 10, 1) |
| service | `internal/services/scorecard_metrics.go` | pure metric functions and `BuildScorecardHeadline` |
| service | `internal/services/bench_scorecard_service.go` | types, `ScoreRun`, evidence loading, scoring, citation and oracle checks |
| service | `internal/services/bench_scorecard_service_guards.go` | request guard, task-load error mapping, infra-block reasons, cancel guard |
| dto / mapper | `internal/dtos/scorecard_dto.go`, `internal/mappers/scorecard_mapper.go` | `ScorecardDTO`, `ToScorecardDTO` |
| cli | `internal/cli/bench_score_command.go` | flags, argument check, text output |

Spec §5 lists `bench_scorecard_service_scoring.go`; per D39 that code lives in `bench_scorecard_service.go`.

## Rules
- A task is `infra_blocked` with the first matching reason of spec §4.3; runs Forge refused or failed are still scored.
- Since feature 012 (D35) no oracle check is met unless the simulation layer passed: rules such as "no emails on
  weekends" also hold on the empty ledger of a failed run. `oracle_reason` in the task row says why.
- Recall, gap matching, first-emit validity, verified, oracle and false-pass follow spec R06 to R13.
- At most 10 verified claims per task are re-checked with `QuoteVerifierService.CheckClaim`.

## Data on disk
Reads `<run-dir>/<task-id>/workspace/.forge/` only. Writes nothing.

## How to try it
Unit level: `go test ./internal/services/ ./internal/mappers/ ./internal/cli/ -run 'Scorecard|ScoreRun|BenchScore'`.
End to end needs S68's wiring.

## Decisions taken
- Step helpers of spec §4.3 were renamed or inlined: `validateScoreRunRequest` is `guardScoreRunRequest`, `resolveTaskIDs` is `resolveScorecardTaskIDs`,
  `loadBenchTask` is inlined in `scoreOneTask`, `classifyTask` is `findEvidenceBlockedReason`, `checkOracle` is `scoreOracle`.
- `ErrScorecardInternal` has the extra reason `list_tasks` (the task set cannot be listed; exit 1). R03 only names `load_task`.
- The oracle window mismatch and the time-zone block apply only to tasks that have oracle checks. A task without checks is scored even when its run window or zone is odd.
- A task without oracle checks prints `oracle n/a` in the task row (spec §4.6 says `n/d` only for rates; this is a flag, not a rate).
- Failures that are not the user's fault (`list_tasks`, `load_task`) are logged with `logger.Error` before they are returned. Each unreadable artifact logs one Warn line with the task id, the file label and the error, never file contents.
- The run's time-zone location is loaded once by the guards and kept on the evidence, so scoring has no time-zone error path.
- New package-level names carry the domain prefix (`scorecard…`, `benchScore…`) so parallel wave-8 specs cannot clash.
