# S67 · Bench runner (`forge bench run`): what was built

S67 adds the ForgeBench runner: it loads S59's tasks, checks them, and runs each one as a real
`forge exec --json --persona <file> --stop-after simulate -- <request>` child process (S18's `adapters.ProcessRunner`)
in its own fresh folder, at most `--parallel` at once, with an allowlist environment. Every task ends as `completed`,
`error_infra` (with a reason) or `cancelled`; the runner never scores (S66 does). `run.json` is saved before the first
task and again at the end. The command `forge bench` / `forge bench run` exists as `newBenchCommand`, but it is **not
wired yet**: `internal/app/app.go` and `internal/cli/root_command.go` are unchanged; S68 (wire-wave-8) builds the
service, registers the command and adds the e2e rows T31 and T32.

## Commands
| command | flags | exit codes |
|---|---|---|
| `forge bench` | — | help listing `run`, 0 |
| `forge bench run` | `--tasks dir` (embedded), `--filter text` (all), `--out dir` (`.forge-bench`), `--parallel n` (2, 1–8), `--task-timeout dur` (30m, 1m–6h), `--binary path` (this forge), `--label name` | 0, 1, 2, 3, 4, 9, 10 |

Summary printed to stdout whenever a run comes back (also before an exit 9 or 10 error):
```
Bench run run-20261128T090000-0a1b2c: 2 tasks · 1 completed · 1 error_infra · 0 cancelled
  job-search-agent    completed    exit 8   250s
  social-weekly-post  error_infra  timeout  1800s
Results: .forge-bench/runs/run-20261128T090000-0a1b2c/run.json
```

## Library API (for S66, S68, S70)
- `services.NewBenchRunnerService(BenchRunnerDependencies, BenchRunnerSettings) BenchRunnerService` with
  `LoadBenchTasks`, `RunBench`, `RunTasks` (re-runs every option and task guard; keeps no per-call state, so concurrent
  calls are safe, each with its own random run id).
- Pure helpers: `PlanBenchWorkspace`, `BuildBenchEnvironment`, `BuildBenchExecCommand`, `RedactBenchOutput`,
  `CountBenchEventLines`, `ClassifyBenchTaskOutcome`, `BenchInfraBlockedTasks` (for S66's `InfraBlockedTasks`),
  `BenchRunFilePath(out, runID)`.
- `repositories.NewBenchRunRepository(projectFileStore)`: `BenchRunExists`, `SaveBenchRun`, `FindBenchRun`
  (`fs.ErrNotExist` when missing, `*apperrors.ErrUnsupportedBenchRunVersion` with `Supported` = 1 for any other version),
  `SaveBenchTaskRun`, `SaveBenchPersona`, `SaveBenchTaskOutput`, `SaveBenchTaskMarkers`; `BenchRunFolder`, `BenchTaskFolder`.

## Files by layer
| layer | files |
|---|---|
| models | `internal/models/bench_run.go` |
| errors | `internal/apperrors/bench_errors.go` (11 errors, §4.7) |
| repository | `internal/repositories/bench_run_repository.go` |
| service | `internal/services/bench_runner_service.go` (the `RunBench` / `LoadBenchTasks` / `RunTasks` story and its plumbing), `bench_runner_service_guards.go` (options, out folder, tasks, binary, run id), `bench_isolation.go` (pure §4.3/§4.4 functions) |
| cli | `internal/cli/bench_command.go` (command + unexported `benchRunSummary`) |

## Rules
- Order: options (R01) → load and filter tasks (RunBench only) → task list guards (empty → exit 3, duplicate id, id
  shape, blank request, enums, `CheckPersona` → exit 2) → binary made absolute and `LookPath` (exit 9) → run id →
  run id unused (exit 4; a failing exists check or random source is exit 1) → `run.json` running → tasks. Nothing is
  written before the run id check passes.
- `--out` must be relative, already clean, not `.`, without `..`, and not the Forge folder or inside it.
- Repository errors: an `ErrBenchTaskFileInvalid` (checked first) → `ErrInvalidBenchTask` (exit 2), `fs.ErrNotExist`
  → `ErrBenchTasksNotFound` (exit 3), anything else → `ErrLoadingBenchTasks` (exit 1). Every task is loaded before
  the filter, so a broken task fails the run even when filtered out.
- Child: argv of R14 (goal after `--`), working folder `<task>/workspace`, timeout `--task-timeout`, 16 MiB output cap,
  no stdin, never a shell. Environment: only the §4.3 allowlist (relative path variables made absolute), then
  `FORGE_DIR`, `FORGE_PROJECT_DIR`, `FORGE_DEPLOYER=fake`, `TMPDIR`, `FORGE_HOME=<task>/forge-home` and
  `FORGE_INTERNAL_COMMANDS=1`; sorted by name, never nil.
- Forge home: each task has its own, so two tasks or two compared builds share no research answers and no global
  memory. Only the person's price list (`cache/model_prices.json`) is copied into it, so costs stay known; nothing else is.
- Classification follows the §4.4 table; exit code is -1 when the child did not exit by itself or never started.
  Event lines are counted on the raw stdout, then `ANTHROPIC_API_KEY` / `OPENAI_API_KEY` values of 8+ bytes are
  replaced with `[redacted]` (longest first) before `stdout.jsonl` and `stderr.log` are saved.
- A persona, marker or price list write failure is `error_infra`/`workspace_failed` and the child never starts. A failing save of
  `stdout.jsonl`, `task.json` or the final `run.json` is logged, the final `run.json` is still tried, and the first
  failure (in task order) is returned as `ErrSavingBenchRun` (exit 1), which beats exit 9 and 10.
- Final status: `cancelled` (run context cancelled or any task cancelled; exit 10) › `incomplete` (any
  `error_infra`; exit 9) › `completed` (exit 0). Tasks `RunBounded` never started go through the same per-task
  step with the cancelled context: `cancelled`, exit -1, empty `stdout.jsonl` and `stderr.log`, `task.json` and one
  `bench task ended` Info line, exactly like a task cancelled just before its child would start.
- Known gap (review F03): on a timeout or cancel, S18's `ProcessRunner.Run` returns an empty `ProcessResult`, so a
  timed-out task saves an **empty** `stdout.jsonl` and `event_lines` 0 today, not "stdout so far" (E25, §4.2 example).
  Fixing it needs S18 to return the buffered output with the timeout error (a follow-up spec outside S67's Owns cell).
- Gates (review F10): the runner passes each task's persona file unchanged; the persona `gates:` block
  (`models.Persona.Gates`, S59) is how a bench run approves `sign_intent` / `design_pick` / `accept`. A child that
  still stops at a gate exits 5, which D08 counts as `completed` (a scorable outcome for S66).
- A bad task file found while listing (no task id yet) is `ErrInvalidBenchTask` named by its file path; every logged
  failure carries `run_id` and, for an invalid task, `task_id`.

## Data on disk
Under the project folder: `<out>/runs/<run-id>/run.json`, and per task `<task-id>/{task.json, persona.yaml,
stdout.jsonl, stderr.log, tmp/.keep, workspace/.forge-bench-workspace}`; the child writes its own
`workspace/.forge/…`. `task.yaml`, `reference_spec.yaml` and the state oracle are never written.

## How to try it
```
go test ./internal/services/ -run 'Bench|RunTasks|LoadBenchTasks'
go test -race ./internal/services/ -run 'TestRunBench|TestRunTasks'
go test ./internal/repositories/ -run 'BenchRun|SaveBench|FindBenchRun'
go test ./internal/cli/ -run Bench
```
After S68 wires it: `forge bench run --filter job-search-agent --parallel 1`.
