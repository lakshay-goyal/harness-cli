# S54 verify-ladder review

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/verify_service.go | No test for S40/S41 eval service errors (nodeFromServiceError, evaluateLLMNode, evaluateAgentNode) | fixed (TestRunVerificationTurnsEvalErrorsIntoNodeStatuses) |
| F02 | minor | fixer | internal/services/verify_service.go | Untested error branches (L2 edge tests, cancellations, SpecHash, CurrentState note) | fixed (T11, T18, T20 subcases; Warn log added) |
| F03 | minor | human | internal/models/verify_report.go | `LayerResult.Failures` added outside Owns cell; S50 HTML does not render layer failures | fixed by recorded decision; renderer follow-up for S50/S61 (outside S54 Owns) |
| F04 | nit | fixer | internal/mappers/verify_mapper.go | Same fast-path note printed five times | fixed (verifyAppendNewNotes + test) |
| F05 | nit | fixer | internal/services/verify_service.go | carryOverNodeResults dropped error unlogged; misnamed helper | fixed (Warn log, verifyContainsNodeID) |
| F06 | nit | fixer | internal/services/verify_service.go | L1 finish logged twice, unexplained | fixed (comment) |
| F07 | nit | fixer | internal/services/verify_service.go | Event log read once per agent node | fixed (ids kept on verifyRun, test) |

Round 1: 7 findings, 7 fixed, 0 disputed, 0 open blockers, 0 open majors.

## Checks

From my own run of `make verify` (exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed (including -race)
- test_e2e: passed (Go test cache reused)
- cover: passed (total 92.0%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: passed (typescript sidecar, python sidecar 243 passed / 1 skipped via venv pytest, typescript runtime 647 passed)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint did not run.
