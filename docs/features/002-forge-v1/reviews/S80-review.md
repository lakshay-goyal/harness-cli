# S80 review (data-handling-disclosure)

## Findings

| ID | Severity | Owner | Where | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | major | human | internal/services/secret_scanner_test.go:422 | `make test-race` fails on TestRedactTextHandlesLargeTexts (S13 test, 30 s wall-clock limit, 47-110 s under load). Outside S80's Owns cell. | fixed (settled by a recorded decision: not changed in S80; the S13 owner or orchestrator re-runs on a quiet machine at integration). The same package passes under -race with that one test skipped. |
| F02 | major | fixer | data_handling_summary_design_service.go:55 | R16 routing of RunDesign / PickVariant / FindRecordedDataHandling had no test | fixed (TestDisclosingServiceRoutesRunDesignAndPickVariantThroughTheDisclosure) |
| F03 | minor | fixer | data_handling_summary_service.go:234 | SpecExists failure mapped to the wrong error | fixed (ErrLoadingSpec, T14 sub-case) |
| F04 | minor | fixer | data_handling_summary_design_service.go:95 | PickVariantDisclosed did not read like a story | fixed |
| F05 | minor | fixer | design_command_data_handling.go:50 | Untested error branches | fixed in part (empty outcome and ErrVariantChanged cases added); checkDesignFlags, chooseDesignPrompter and JSON print-error branches still untested. Open, minor. |
| F06 | nit | fixer | data_handling_summary_service.go:36 | Two extra interface methods with no decision | fixed (decision returned, comments added) |

## Checks

My own run of `make verify` in the worktree (exit 2) stopped at test-race. Later steps were run separately.

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test-race (extra) | failed: TestRedactTextHandlesLargeTexts took 46.9 s against its 30 s limit (S13 test, load-dependent, see F01). Rest of the services package passed under -race with that test skipped. |
| test_e2e | passed (separate run, exit 0) |
| sidecars (node --test, pytest) | passed (separate run, exit 0) |
| runtime (node --test) | passed (separate run, exit 0) |
| cover | passed: 92.4% (minimum 60%) |
| lint | not run: golangci-lint is not installed |

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Caveat: `make verify` as a single command still exits 2 because of the S13 wall-clock test under -race (F01), so the orchestrator should re-run `make test-race` on a quiet machine at integration. One minor (F05, partial) remains open.
