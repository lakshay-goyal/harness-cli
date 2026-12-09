# S15 review (agent-sidecar-typescript)

## Findings

| ID | Severity | Owner | Round | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | 1 | No test for the -32700 "line too long" answer and continued serving (E11) | fixed (host test + real-launcher 9 MiB test) |
| F02 | minor | fixer | 1 | pendingForgeRequests entry kept after gate timeout or run end; late answer skipped the "answer dropped" log | fixed (forget on timeout and run end; T23 subtests; decision) |
| F03 | minor | fixer | 1 | Default 1 s shutdown wait never asserted | fixed (exported constant, T21 subtest) |
| F04 | minor | fixer | 1 | New agent.run accepted after shutdown or stdin end began | fixed (shuttingDown flag, -32002; test; decision) |
| F05 | nit | fixer | 1 | error_max_budget_usd -32004 message not in spec table or decisions | fixed (test; decision recorded) |
| F06 | nit | fixer | 1 | Untested host error branches | fixed in part (forkSession no-id test added); encode-failure and null-outcome branches stay as unreachable defensive code |
| F07 | nit | fixer | 1 | Forced exit after 500 ms is not in a decision | fixed (decision recorded) |

No blockers. No majors open. No findings disputed.

## Checks

Run by the lead in the worktree (`make verify`, exit 0).

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed (total 88.7%, minimum 60%) |
| lint | not run (golangci-lint is not installed) |
| extra: test-race | passed |
| extra: typescript-sidecar | passed (292 tests, 288 pass, 4 skipped, 0 fail) |
| extra: python-sidecar | not run (no tests in sidecars/python) |
| extra: typescript-runtime | not run (no tests in internal/assets/typescript/runtime) |

## Verdict

ready. 0 blockers and 0 majors open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint did not run.
