# S62 fix-loop review

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/services/fix_loop_service.go | Repeated fix not detected when the body carries the builder marker line | fixed (markers stripped from start body and answer before hash, diff, write; tests added) |
| F02 | minor | fixer | internal/services/fix_loop_service.go | Cancel not checked before PickFixTarget (exit 7 instead of 10) | fixed (check at top of each pass; test added) |
| F03 | minor | fixer | internal/services/fix_loop_service_guards.go | still_failing decided by PickFixTarget order, not the target node's layer | fixed (fixNodeStillFailsInLayer; 12-case table test) |
| F04 | minor | fixer | internal/cli/verify_command.go | --fix-budget range rule copied in three places | fixed (single services.ValidateFixTries) |
| F05 | nit | human | internal/services/fix_loop_service_guards.go | FixLoopRequest lives in services, not requests/ | open (nit; spec section 4.7 defines it there; human may record an exception decision) |
| F06 | minor | fixer | internal/services/fix_loop_service.go | Untested error paths | fixed (tests added; random-source failure maps to ErrPreparingBuild) |
| F07 | nit | fixer | internal/services/fix_budget.go | Untested profileBudget <= 0 branch | fixed (T05 cases; decision recorded) |
| F08 | nit | fixer | internal/services/fix_loop_service.go | checkBuilderAnswer has side effects; fixRunTry lacks step comments | fixed |
| F09 | nit | fixer | internal/services/fix_loop_service.go | Errors returned without a log line | fixed |

Open: 0 blockers, 0 majors, 1 nit (F05).

## Checks

Run by the lead in the worktree with `make verify` (exit 0), venv on PATH.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.2%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed, python-sidecar passed (243 passed, 1 skipped), typescript-runtime passed (662 tests)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
