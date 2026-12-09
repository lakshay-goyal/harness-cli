# S66 review (bench-scorecard)

## Findings

| ID | Severity | Owner | Summary | Round | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | Internal failures not logged; unreadable-artifact cause dropped | 1 | fixed (Error log on list_tasks/load_task, Warn per unreadable artifact, tests added) |
| F02 | major | fixer | Untested error/branch paths (list_tasks, state.json, lint.json, sim) | 1 | fixed (T30 cases, ListTaskIDs failure test, no-oracle-checks test) |
| F03 | minor | fixer | "oracle n/a" and plural withheld line untested, undecided | 1 | fixed (CLI tests, decision recorded in built doc) |
| F04 | minor | fixer | Time zone loaded twice; unreachable internal error branch | 1 | fixed (zone loaded once, kept on evidence) |
| F05 | minor | fixer | Generic package-level names risk wave-8 merge clashes | 1 | fixed (scorecard / benchScore prefixes) |
| F06 | minor | fixer | Built doc missing decisions taken | 1 | fixed ("Decisions taken" section added) |
| F07 | nit | fixer | Func-slice dispatch, misleading blocked-row constructor | 1 | fixed (plain calls, newScorecardRow, step comments) |

Open blockers: 0. Open majors: 0.

## Checks

From my own run of `make verify` (exit 0), with the Python venv on PATH:

- fmt_check: passed
- vet: passed (including -tags e2e)
- build: passed
- test: passed (go test, and go test -race)
- test_e2e: passed
- cover: passed, total 92.1% (minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: passed (typescript-sidecar, python-sidecar 243 passed / 1 skipped, typescript-runtime 662 passed)

## Verdict

ready. All 7 findings are fixed, 0 blockers and 0 majors are open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
