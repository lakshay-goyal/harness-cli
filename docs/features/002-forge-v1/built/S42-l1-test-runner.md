# S42 · L1 test runner: what was built

No command is added; S45 (wire-wave-5) wires it and S54 / S46 call it.

## Files by layer (package `internal/services`)
- `node_test_report_parser.go`: `ParseNodeTestReport` (JUnit XML to cases), `ClassifyNodeTestCase`, `NodeTestReportError`.
- `l1_runner_service_test_file_runner.go`: `NodeTestFileRunner` (`CheckVersion`, `RunTestFile`), `NodeTestArguments`, settings and defaults. Shared with S43.
- `l1_runner_service.go`: `L1RunnerService.RunNodeTests` (the feature function), `NodeTestFilePath`, settings, layer building, logging.
- `l1_runner_service_guards.go`: context, blank-id and unknown-id guards.

## Rules
- One `node --test --test-reporter=junit` process per node file, fanned out with `RunBounded` (4 workers by default).
- Fail closed: a crashed file, a file with no tests, a timeout, a bad report, an oversized report or a non-zero exit with no failing test is never `pass`.
- Errors returned: `ErrInvalidInput` (field `node`), the spec error unchanged, the context error unchanged. Everything else is data in the `LayerResult`.
- Logs hold ids and statuses only, never test output.

## Data on disk
Reads `tests/nodes/<node-id>.test.ts` from the project FileStore. Writes nothing.

## How to try it
`go test -vet=off ./internal/services/ -run 'NodeTestReport|ClassifyNodeTestCase|RunTestFile|RunNodeTests'`

## Checks
- fmt-check, build, test (with `-vet=off`), test-e2e, cover (91.7%): passed.
- vet: FAILED, caused by the red test file `l1_runner_service_test_file_runner_test.go:109` (`suspect or`, a redundant `||`). Tests were not edited.
- test with `-race`: FAILED on T23 only, caused by `fakeL1NodeRunner` appending to `runRequests` without a lock while 4 workers run. Production code is race-free.
- lint: not run (golangci-lint not installed). Sidecar suites: not touched.
