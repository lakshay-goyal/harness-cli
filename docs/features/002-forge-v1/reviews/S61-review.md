# S61 review (round 1)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/cli/cli_test.go | T05 looked for the HTML page in the project store; it is in the Forge store | fixed |
| F02 | blocker | fixer | tests/e2e/wave_07_e2e_test.go | T08 same-minute `-2.json` suffix check wrong | fixed |
| F03 | blocker | fixer | tests/e2e/wave_07_e2e_test.go | Full-ladder e2e rows T09-T14 exit non-zero. Rubric fixture added (T11, T12 pass). T09, T10, T13, T14 still stop at L2: eval runs have no connectors (S40 createMissingConnectorRegistry), outside the S61 Owns cell | open |
| F04 | blocker | fixer | tests/e2e/wave_07_e2e_test.go | T16 read n8n-out instead of n8n-out/n8n | fixed |
| F05 | blocker | fixer | tests/e2e/wave_07_e2e_test.go | T20 proposal path (v1.1.0.md); wiring correct | fixed |
| F06 | major | fixer | tests/e2e/wave_07_e2e_test.go | make test-e2e fails (now 4 tests, all from F03) | open |
| F07 | minor | fixer | internal/app/app.go | Second SecretScanner for the logger; accepted exception recorded in built doc | fixed |
| F08 | minor | fixer | internal/app/app.go | Untested render-error branch in reportPageWriter | fixed |

## Checks

From my own run of `make verify` (pyvenv PATH):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed (go test ./... and Python sidecar suite)
- test_e2e: failed. 4 tests fail: TestVerifyWritesTraceabilityWithL4Criteria, TestVerifyRunsTheHolisticJudgeAndMarksAFallback, TestBuildVerifySimulateRunWithoutSeededPhases, TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun. Verify stops at L2 with `l2 edge test could not run` (connector_not_configured).
- cover: passed when run alone (92.1%, minimum 60%); `make verify` stops before it because e2e fails
- lint: not run (golangci-lint not installed)
- extra: no separate node/pytest suite beyond those in make verify; not run separately

## Verdict

not ready. 1 blocker (F03) and 1 major (F06) are open. The remaining e2e failures need an orchestrator decision: eval runs refuse every connector (S40 eval_runner.ts.tmpl), which is outside the S61 Owns cell. No test was weakened.
