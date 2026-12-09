# S21 review

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | minor | fixer | internal/repositories/report_repository.go:153 | No test for the length guard in parseReportFileName | fixed (T17/T18 ignore `verify-.json`, `verify-x.json`; mutant now fails) |
| F02 | minor | fixer | internal/repositories/report_repository.go:176 | No test for the '-' prefix guard in parseReportNumber | fixed (T17/T18 ignore names with no dash before the number; mutant now fails) |
| F03 | nit | fixer | internal/repositories/report_repository_test.go:150 | Test lines discard errors with `_` | fixed (errors checked; two FileExists discards outside the finding remain, optional) |

Round 1: 3 findings, 3 fixed, 0 open, 0 blockers, 0 majors.

## Checks

From the lead's own run of `make verify` (exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed (cached result)
- cover: passed (total 89.7%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed; python-sidecar passed (227 passed, 1 skipped); typescript-runtime not run (no tests in the folder)

## Verdict

ready. 0 blockers and 0 majors open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
