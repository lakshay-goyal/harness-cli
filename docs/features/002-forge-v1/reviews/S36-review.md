# S36 review (wire-wave-4)

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/use_policy_service.go:399 | runClassifier keeps ErrInvalidInput (exit 2) with no unit test; edit is outside the S36 Owns cell (S28 file) | fixed: TestClassifyRequestKeepsAnInvalidInputErrorFromTheCoreAtExitTwo added. Out-of-Owns edit to use_policy_service.go is recorded. |
| F02 | minor | fixer | internal/app/app.go:405 | Three wave-4 start-up error returns (designWeights, typeScriptTemplates, compileTargets) and LoadNodeConfig are untested | fixed in part: bad FORGE_NODE_COMMAND test added (app_wave_four_test.go). Other three returns are an accepted gap (review-only row T04). |
| F03 | nit | fixer | internal/app/app.go:120 | Extra blank lines in repositorySet | open: cosmetic, left as is (not a blocker or major) |

## Checks

Run by the lead with `make verify` (venv on PATH), exit 0.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 91.6%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed, python-sidecar passed (243 passed, 1 skipped), typescript-runtime passed (615 pass, 0 fail)

## Verdict

ready. 0 blockers and 0 majors open; all required checks passed. Open: F03 (nit).
