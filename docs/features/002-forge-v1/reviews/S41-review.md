# S41 review (agent-node-trajectory-evals)

## Findings

Round 1. Statuses are after the fixer commit 8e08a64.

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/services/trajectory_checks_test.go | T07 expected step 39, call 21 is at step 41 | fixed (test expectation corrected, decision recorded) |
| F02 | blocker | fixer | internal/services/trajectory_eval_service_test.go | T11 context index 35 should be 37 | fixed |
| F03 | minor | fixer | docs/features/002-forge-v1/built/S41-agent-node-trajectory-evals.md | Built doc described a red state | fixed |
| F04 | minor | fixer | internal/services/trajectory_eval_service.go | Threshold failures dropped when 20+ per-run failures | disputed: spec T14/E23 pins the first 20 failures in run order; status and metrics still show the threshold result |
| F05 | minor | fixer | trajectory_eval_service_guards.go | Untyped errors for bad verdicts | fixed (ErrTrajectoryVerdictInvalid) |
| F06 | minor | fixer | trajectory_eval_service.go | trajectoryJudgeInput branches untested | fixed |
| F07 | minor | fixer | internal/apperrors/trajectory_eval_errors.go | Error messages and codes untested | fixed |
| F08 | minor | fixer | trajectory_eval_service.go | Cancel not checked when no run is judged | fixed |
| F09 | minor | fixer | trajectory_eval_service_guards.go | Non-guard code in guards file | fixed |
| F10 | nit | fixer | trajectory_eval_service.go | Cancel checked before judge error | fixed |
| F11 | nit | fixer | trajectory_eval_service_guards.go | Hidden coupling in trajectoryNeedsJudging | fixed |
| F12 | nit | fixer | trajectory_eval_service.go | Pointer-slice trick | fixed |
| F13 | nit | fixer | trajectory_eval_service.go | Empty ToolUseID matching | fixed (decision recorded) |

Open blockers: 0. Open majors: 0.

## Checks

From my own `make verify` run in the worktree.

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed: total 91.9% (minimum 60%) |
| lint | not run: golangci-lint is not installed |
| extra | passed: test-race, Python sidecar suite and typescript-runtime (615 tests, 0 fail) |

`make verify` ended with "all checks above ran".

## Verdict

ready. No blockers or majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run, which is not a failure.
