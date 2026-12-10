# S84 · Lint test index: what was built

No command or flag is added. S84 gives `forge lint` and the verify ladder a second lint service. S85 wires it.

## What it does
`NewTestIndexedSpecLintService` lints like S12's `NewSpecLintService`. After a passed build (phase `build` passed and the
newest `build_compiled` gate approved) it fills `LintInput.TestIndex` from the real test artifacts, so L0-07 reports a
success criterion whose test is gone (`has no test in the test index`, exit 6). Before a build nothing changes.

## Files by layer (all `internal/services/`)
- `lint_test_index.go`: `LintBuildStateReader`, path helpers, `isBuildDone`, `isVerifyPassed`, `buildLintTestIndex` and the four evidence checks.
- `lint_test_index_service.go`: the constructor, `LintSpec` (one story, six steps), `withTestIndex` and `testIndexRule` (merged here from the spec's separate `_inputs_testindex.go`, D39).
- `lint_test_index_service_guards.go`: nil-dependency guard and the "S12 checks pass" guard.
- Tests: `lint_test_index_test.go`, `lint_test_index_service_test.go`, `spec_lint_service_inputs_testindex_test.go`.

## Rules
- Test id is `L1:<node id>` (`NodeTestCoverPrefix`). Each covered criterion is a key, with `[]` when it has no test.
- Evidence by kind: S39 kinds need `tests/nodes/<id>.test.ts`; `llm` needs an eval set with a case; `agent` needs a clean trajectory; `branch` needs an edge test file for every outgoing edge.
- Layer-two kinds (llm, agent, branch) are counted without reading their artifacts until verify has passed (R07e).
- Every read failure is an error (exit 1), never a pass. Bad `verify.eval_set` path: exit 2.

## Data on disk
Read-only. Reads `state.json`, the spec, `tests/nodes/`, `tests/edges/` and eval sets. Writes nothing.

## How to try it
`go test ./internal/services/ -run 'TestIsBuildDone|TestBuildLintTestIndex|TestLint|TestWithTestIndex|TestTestIndexedLint'`
