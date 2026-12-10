# S84 review (lint-test-index)

## Findings

Round 1. All five findings were minor or nit with owner "fixer". The fixer fixed all of them (commit 50aee7f).

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | minor | fixer | internal/services/lint_test_index.go | lintEvalSetPath copied S40's eval_set path guard and drifted from it | fixed (now uses isEscapingProjectPath and evalSetFileSuffix; bad-path cases added) |
| F02 | minor | fixer | internal/services/lint_test_index_service_guards.go | guardPlainChecksPass dropped errors, so a one-time failure could pass lint with no test index (fail-open) | fixed (reportPlainFailure fails closed; test added) |
| F03 | minor | fixer | internal/services/lint_test_index_service.go | No test for the R09 branch where buildLintTestIndex fails inside LintSpec | fixed (test added) |
| F04 | nit | fixer | internal/services/lint_test_index_test.go | Both loop iterations used the same t.Run name | fixed |
| F05 | nit | fixer | internal/services/lint_test_index.go | checkNodeEvidence had unnamed (bool, bool, error) results | fixed |

Not an S84 finding: `TestRedactTextHandlesLargeTexts` (secret_scanner_test.go) is a timing test. It fails under `go test -race` (about 53s). It is in a file S84 does not own. It is recorded as an open item for the spec that owns the secret scanner.

## Checks

My own run in the worktree, with the Python venv on PATH.

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test-race (extra) | failed: TestRedactTextHandlesLargeTexts timing (not S84) |
| test_e2e | passed |
| test-sidecars (extra) | passed (243 passed, 1 skipped) |
| test-runtime (extra) | passed |
| cover | passed (total 92.4%, minimum 60%) |
| lint | not run: golangci-lint is not installed |

`make verify` stops at test-race, so I ran the later targets one by one.

## Verdict

ready. 0 blockers and 0 majors are open. fmt_check, vet, build, test, test_e2e and cover all passed. The test-race failure is a timing test outside S84's files, so it is not counted against S84. Lint did not run.
