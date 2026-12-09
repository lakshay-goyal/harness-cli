# S57 review (n8n-target)

## Findings

| ID | Severity | Owner | File | Summary | Status (round 1) |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/n8n_node_mapping_test.go | No test pins "depth = longest path" | fixed (TestN8nDepthIsTheLongestPathFromTheTrigger) |
| F02 | major | fixer | internal/services/n8n_node_mapping_test.go | No test pins sorted `used_by` | fixed (E09 declares sheet_two before sheet_one) |
| F03 | minor | fixer | internal/apperrors/n8n_errors.go | ErrN8nNodeTypesInvalid message and code untested | fixed |
| F04 | minor | fixer | docs/features/002-forge-v1/built/S57-n8n-target.md | Built doc lacks the mapping table | fixed |
| F05 | minor | fixer | internal/services/n8n_target.go | Raw catalog-key and HTTP-method strings | fixed (named constants) |
| F06 | nit | fixer | internal/services/n8n_target.go | check/transform only via default branch | fixed (explicit case) |
| F07 | nit | fixer | internal/services/n8n_target.go | Trigger scan and roots computed twice | fixed (findN8nTriggerNode, roots once) |
| F08 | nit | fixer | internal/services/n8n_target_test.go | IIFE rows and `main` closure in tests | fixed (two cron rows keep closures, with a stated reason) |
| F09 | nit | fixer | internal/services/n8n_target.go | Unrecorded behaviours beyond R01 | fixed (kept, recorded as decisions) |

Open blockers: 0. Open majors: 0.

## Checks

Run by the lead with `make verify` (Python venv on PATH), exit 0.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.0%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar, python-sidecar (243 passed, 1 skipped) and typescript-runtime (647 pass) all passed

## Verdict

ready. 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
