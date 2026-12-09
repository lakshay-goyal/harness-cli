# S33 review (design-scoring)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | minor | fixer | design_scoring_service_criteria_test.go | No test for an edge from an unknown node (ghost -> send) | fixed (T10 case) |
| F02 | minor | fixer | design_scoring_service.go | Negative-input guards untested | fixed (new T30) |
| F03 | minor | fixer | design_scoring_service_criteria_test.go | T13 skipped Measured check for zero/negative budget | fixed |
| F04 | minor | fixer | design_scoring_service.go | Missing named cap constant; duplicate 10000 constant | fixed (humanEffortZeroAtApprovalsPerWeek, models.MaxDesignPoints) |
| F05 | nit | fixer | design_scoring_service_guards.go | Criterion names typed twice | fixed (designCriterionNames()) |
| F06 | nit | fixer | design_scoring_service.go | Two open behaviours not recorded | fixed (two decisions recorded in the fixer result) |

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 90.7%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed; python-sidecar passed (227 passed, 1 skipped)

## Verdict

ready: 0 blockers and 0 majors open; all required checks passed.
