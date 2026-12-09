# S56 review (version-store-rollback)

## Findings

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | internal/services/version_service.go:268 | A stored report with a bad time value (`*time.ParseError`, or a non-string `created_at`) gave ErrLoadingVersionStore (exit 1) instead of ErrVersionSourceInvalid (Record) / ErrVersionCorrupt (Promote). | fixed (round 1; T16 and T43 cases added and checked to fail on old code) |
| F02 | minor | fixer | internal/services/version_service_guards.go:156 | Several typed error paths had no test (to_version not in index, meta.json naming another version, live.json write failure on Promote, store read failures). | fixed (round 1; new table cases and TestVersionServiceStoreReadFailuresAreLoadingErrors) |
| F03 | nit | fixer | internal/services/version_service_guards.go:52 | Spec-path rules copy S05's guard. | fixed (comment plus follow-up decision) |
| F04 | nit | fixer | internal/cli/history_command.go:50 | history and rollback use deployFlagError with no explanation. | fixed (comment) |
| F05 | nit | fixer | internal/services/version_service.go:20 | Store file path constants repeat the repository layout. | fixed (comment) |

Open blockers: 0. Open majors: 0.

## Checks

Run by the lead in the worktree: `PATH=<pyvenv>/bin:$PATH make verify`, exit 0.

| Check | Result |
|---|---|
| fmt_check | passed |
| vet | passed |
| build | passed |
| test | passed |
| test_e2e | passed (Go e2e result served from the test cache) |
| cover | passed (total 91.8%, minimum 60%) |
| lint | not run (golangci-lint is not installed) |
| extra | passed: typescript-sidecar, python-sidecar (243 passed, 1 skipped), typescript-runtime |

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint did not run.
