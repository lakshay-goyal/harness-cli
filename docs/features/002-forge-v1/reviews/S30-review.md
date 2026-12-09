# S30 review (research-facets)

## Findings

| ID | Severity | Owner | Where | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | fixer | research_facet_service.go:309 | Resume-path integrity checks (run id, planned count, missing staged file, append failure) untested | fixed (T45, T46, T47; mutations M4/M5 fail) |
| F02 | minor | fixer | research_facet_service.go:536 | RunBounded errors discarded | fixed (adapter_error, T48) |
| F03 | minor | fixer | research_facet_service.go:731 | No guard that all facets are staged/appended before append | fixed (guardAllFacetsStagedOrAppended, T49) |
| F04 | minor | fixer | research_facet_service.go:230 | ResetFacets mislabels failing file | fixed (facetResetFileNames, T43 subtest) |
| F05 | minor | fixer | research_facet_service.go:63 | New names lack research/facet word | fixed (renamed) |
| F06 | nit | fixer | research_run_errors.go:28 | Doc comment says the opposite | fixed |
| F07 | nit | fixer | research_facet_service.go:691 | facetRecordFor silent throwaway record | fixed (recordIndex) |

Round 1: 7 findings, 7 fixed, 0 disputed, 0 open.

## Checks

From my own run of `make verify` (exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 90.2%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar, python-sidecar (pyvenv pytest) and typescript-runtime suites passed

## Verdict

ready: 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
