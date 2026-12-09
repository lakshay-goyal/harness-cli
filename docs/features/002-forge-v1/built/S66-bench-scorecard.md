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
- Recall, gap matching, first-emit validity, verified, oracle and false-pass follow spec R06 to R13.
- At most 10 verified claims per task are re-checked with `QuoteVerifierService.CheckClaim`.

## Data on disk
Reads `<run-dir>/<task-id>/workspace/.forge/` only. Writes nothing.

## How to try it
Unit level: `go test ./internal/services/ ./internal/mappers/ ./internal/cli/ -run 'Scorecard|ScoreRun|BenchScore'`.
End to end needs S68's wiring.
