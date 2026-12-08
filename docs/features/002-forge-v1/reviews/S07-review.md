# S07 review (core-adapter-contract)

## Findings

| ID | Severity | File | Summary | Status |
|---|---|---|---|---|
| F01 | blocker | internal/adapters/scripted_judge_adapter_test.go:116 | T45 subtest "escaped characters are not decoded first" used the same materials as the prior subtest but expected a different result; make verify stopped at test | fixed (cf88892: test now sends the JSON-escaped form; stricter, production code unchanged) |
| F02 | minor | internal/adapters/scripted_core_adapter.go:119 | `"structured_output": null` counted as present, so a schema request got `null` back with no error | fixed (null treated as missing; new subtest in T39) |
| F03 | minor | internal/apperrors/core_errors.go:54 | Judge branch of ErrScriptedCallUnmatched.Error() untested | fixed (T17 asserts the exact message) |
| F04 | nit | internal/adapters/events.go:58 | IsJSONObject and StopReasons exported beyond spec section 4 | fixed (doc comments mark them shared helpers, not contract; no behaviour change) |

Open: 0 blockers, 0 majors, 0 minors, 0 nits.

## Checks

Run by the lead in the worktree (`make verify` exit 0).

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed |
| cover | passed (total 81.2%, minimum 60%; adapters 95.8%) |
| lint | not run: golangci-lint is not installed |
| extra: test-race | passed |
| extra: sidecar and runtime suites (typescript, python, typescript-runtime) | not run: no tests in those folders |

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run (tool missing), which is not a failure.
