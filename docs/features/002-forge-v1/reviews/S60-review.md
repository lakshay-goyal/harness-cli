# S60 review (round 1)

## Findings

| ID | Severity | Owner | Summary | Status |
|---|---|---|---|---|
| F01 | major | fixer | Plain-file --from gave exit 1 instead of exit 3 | fixed |
| F02 | major | fixer | Service never logged failures | fixed |
| F03 | major | fixer | ErrLoadingRecipeProposals path untested | fixed |
| F04 | minor | human | R19 vanished-recipe case not built | fixed (decision recorded, built doc noted) |
| F05 | minor | fixer | Checklist-duplicate drop untested | fixed |
| F06 | minor | fixer | CurrentForgeDirectory untested | fixed |
| F07 | minor | fixer | Stale rule written twice, recipes loaded twice | fixed |
| F08 | minor | fixer | Generic package-level names | fixed |
| F09 | nit | fixer | Duplicate version pattern with S14 | fixed (decision recorded; S14 file is outside the Owns cell) |
| F10 | nit | fixer | recipe_id/target_version not checked against id | fixed |
| F11 | nit | fixer | Blank reject reason fallback | fixed |

Fix commit: 4030a7f.

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 92.0%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-runtime passed; python-sidecar passed (243 passed, 1 skipped)

## Verdict

ready. 0 blockers and 0 majors open; all required checks passed.
