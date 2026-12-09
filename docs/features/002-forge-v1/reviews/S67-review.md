# S67 bench-runner review

## Findings

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/bench_runner_service.go:129 | No test that RunTasks re-runs the option guard | fixed (TestRunTasksWithBadOptionsReturnsInvalidInput) |
| F02 | minor | fixer | bench_runner_service.go:319 | Tasks never started after a cancel got no task.json or output files | fixed (runAllBenchTasks; T21 extended) |
| F03 | minor | human | bench_runner_service.go:370 | E25 "stdout so far" cannot hold: S18 returns empty output on timeout | fixed (known gap in built doc plus recorded decision; follow-up spec for S18) |
| F04 | minor | fixer | bench_isolation.go:201 | Bare exit numbers in classifyBenchExitCode | fixed (apperrors.ExitCode* constants) |
| F05 | minor | fixer | apperrors/bench_errors.go:22 | Error codes, Unwrap and Error text untested | fixed (bench_errors_test.go; T12 checks exec.ErrNotFound) |
| F06 | nit | fixer | cli/bench_command.go:116 | "-" detail branch untested | fixed (T27) |
| F07 | nit | fixer | bench_runner_service.go:353 | runBenchChild did three jobs | fixed (runOneBenchTask in 5 steps, runBenchExec) |
| F08 | nit | fixer | apperrors/bench_errors.go:166 | Constants repeated in messages | fixed (Supported field; timeout message from constants) |
| F09 | nit | fixer | bench_runner_service.go:202 | Empty task id in load error; task_id not logged | fixed |
| F10 | minor | human | CROSS-SPEC.md:79 | Persona gate approval may be undecided | disputed: models.Persona.Gates exists (persona.go:18); seed persona.yaml:6-8 sets sign_intent approve and design_pick recommended; S67 saves and passes Gates unchanged (T09). Settled by a recorded decision, so closed. |

Round 1: 10 findings, 9 fixed, 1 disputed with evidence. 0 open blockers, 0 open majors.

## Checks

From my own run of `make verify` (exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed (S67 e2e rows T31/T32 belong to wire-wave-8 and do not exist yet)
- cover: passed (total 92.2%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: typescript-sidecar passed; python-sidecar passed (243 passed, 1 skipped); typescript-runtime passed

## Verdict

ready. 0 blockers and 0 majors open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run. Known gap: a timed-out task saves an empty stdout.jsonl (needs an S18 follow-up).
