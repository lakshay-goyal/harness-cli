# S61 review (round 2)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | human | tests/e2e/wave_07_e2e_test.go | Rows T09, T10, T13, T14 fail at L2: S40 eval_runner.ts.tmpl createMissingConnectorRegistry gives connector_not_configured (next_post->draft) and missing_input (publish->record). Outside the S61 Owns cell; needs an orchestrator decision (fixture connectors in eval runs, or e2e fixture spec with no connector node on L2 data edges). Same as round 1 F03/F06 | open |
| F02 | minor | fixer | docs/features/002-forge-v1/built/S61-wire-wave-7.md | Built doc now has an "Open items" section naming the four failing rows and the cause | fixed |

Round 1 (all closed except the item merged into F01): F01 T05 store path fixed; F02 T08 suffix fixed; F03 T09-T14 partly fixed (T11, T12 pass; rest now F01); F04 T16 path fixed; F05 T20 path fixed; F06 e2e red (now F01); F07 second SecretScanner accepted and recorded; F08 render-error branch tested.

## Checks

From my own run of `make verify` (pyvenv PATH):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: failed. 4 tests fail: TestVerifyWritesTraceabilityWithL4Criteria, TestVerifyRunsTheHolisticJudgeAndMarksAFallback, TestBuildVerifySimulateRunWithoutSeededPhases, TestMonitorTripsAndCapturesARegressionFixtureAfterAFailedRun (L2 connector_not_configured)
- cover: not run in make verify (it stops at test-e2e); fixer measured 92.1% separately
- lint: not run (golangci-lint not installed)
- extra: Python sidecar suite and runtime tests passed in the fixer's separate run (243 passed, 1 skipped)

## Verdict

not ready. 1 blocker (F01, owner human) is open and make test-e2e fails. It needs an orchestrator decision on eval-run connectors (S40/S43). No test was weakened.
