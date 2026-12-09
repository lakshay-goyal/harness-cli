# S70 review (ab-paired-runner)

## Findings

| ID | Severity | Owner | Where | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/bench_ab_service_test.go:949 | T21 did not prove no arm starts after a cancel (R16) | fixed: T21 asserts the exact RunTasks call list; mutation check failed as expected |
| F02 | minor | fixer | internal/services/bench_ab_service_guards.go:174 | Untested fail-closed branches (missing row, baseline infra_blocked, baseline ScoreRun failure, cancelled status with nil error, source name) | fixed: new T20/T21/T35 subtests; three mutations each caught |
| F03 | minor | fixer | internal/services/bench_ab_service.go:158 | Cancel during version preflight exited 9 instead of 10 | fixed: returns ErrBenchABCancelled (exit 10); T34 requires exit 10; decision recorded |
| F04 | nit | fixer | internal/services/bench_ab_service.go:101 | S67 errors logged twice | fixed: not re-logged; T13/T14/T35 check it; decision recorded |
| F05 | nit | fixer | internal/cli/bench_ab_command.go:31 | newBenchABCommand 41 lines | fixed: flags moved to addBenchABFlags (32 lines) |

Open blockers: 0. Open majors: 0.

## Checks

Run by the lead with `make verify` (Python venv on PATH), exit 0.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.3%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (TypeScript runtime node --test 662 pass; Python sidecar suite and race tests ran inside make verify)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
