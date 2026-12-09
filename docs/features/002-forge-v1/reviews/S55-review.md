# S55 review (monitors-regressions)

## Findings

Round 1. All findings were raised by the reviewer and fixed in commit 46ea6d2.

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/monitor_service.go | driftSamples dropped trace read errors silently | fixed (judge_drift unknown, names the run, no judge call; T14 case) |
| F02 | minor | fixer | monitor_service_test.go | No test pinned the sorted drift RunID | fixed (T14 case plus table test) |
| F03 | minor | fixer | monitor_service.go | Several judge_drift branches untested | fixed (unknown-cases table, T13 case) |
| F04 | minor | fixer | monitor_service.go | Trace spans re-read up to three times per call | fixed (per-call spansByRunID, read-once test) |
| F05 | minor | fixer | built/S55-monitors-regressions.md | No Tests or Checks section | fixed |
| F06 | nit | fixer | monitor_service.go | Wrapped context.Canceled branch untested | fixed (T17 case) |
| F07 | nit | fixer | monitor_service_guards.go | Magic threshold bounds | fixed (named constants) |
| F08 | nit | fixer | internal/cli/monitor_command.go | Reuses helpers named for deploy and status | fixed (outside Owns cell; recorded as a cross-spec item) |
| F09 | nit | fixer | monitor_service.go | Stuttering invalid-verdict message | fixed (uses Reason via errors.As) |

## Checks

From my own run of `make verify` (exit 0), with the pytest venv on PATH.

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed (existing suite; T21 is handed to S61 and was not written here) |
| cover | passed: total 91.9% (minimum 60%) |
| lint | not run: golangci-lint is not installed |
| extra | test-race passed; typescript-sidecar passed; python-sidecar passed (243 passed, 1 skipped); typescript-runtime passed (647 tests) |

## Verdict

ready. 0 blockers and 0 majors are open. fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run, which is not a failure. T21 (e2e) is deferred to S61.
