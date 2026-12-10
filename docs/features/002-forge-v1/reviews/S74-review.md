# S74 review (north-star-metric)

## Findings

Round 1. Reviewer found 9 findings (4 minor, 5 nit); the fixer fixed all 9 in commit b88fbe2. None disputed.

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | minor | fixer | internal/services/north_star_service_guards.go | Reason texts not in the spec table | fixed (kept, recorded as decision, listed in built note) |
| F02 | minor | fixer | internal/apperrors/north_star_errors.go | Error codes and messages untested | fixed (north_star_errors_test.go) |
| F03 | minor | fixer | internal/services/north_star_service.go | Untyped errors.New sentinels in services | fixed (bool field and typed apperror) |
| F04 | minor | fixer | internal/services/north_star_service.go | Age rule inline in measureProject | fixed (decideNorthStarEligibility in guards) |
| F05 | nit | fixer | internal/services/north_star_service_opener.go | Missing doc comments on exported methods | fixed |
| F06 | nit | fixer | internal/services/north_star_service_opener.go | Opener in a third file | fixed (built note explains the D13 seam) |
| F07 | nit | fixer | internal/cli/metrics_command.go | Ignored write errors in text output | fixed (single write, error returned) |
| F08 | nit | fixer | internal/services/north_star_service.go | Empty-name fallback untested | fixed (test added) |
| F09 | nit | fixer | internal/services/north_star_service.go | Hard-coded 14 in reason texts | fixed (uses models.NorthStarKeepDays) |

Open blockers: 0. Open majors: 0.

## Checks

Run by the lead in the worktree.

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.4%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: failed. `make verify` stops at `test-race`: `TestRedactTextHandlesLargeTexts` (internal/services/secret_scanner_test.go:423) times out under -race (about 59s). It is an S74-unrelated secret-scanner performance test; the fixer reported the same failure with S74 stashed. S74 tests (`-run NorthStar`) pass. test-sidecars and test-runtime were run individually after: test-sidecars and test-runtime, run individually, both passed.

## Verdict

ready. 0 blockers and 0 majors open, and fmt_check, vet, build, test, test_e2e and cover all passed. The only red item is the pre-existing, unrelated race-mode timeout in the secret scanner test, reported as "extra: failed", not hidden.
