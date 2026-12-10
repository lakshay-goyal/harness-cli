# S82 review (round 3)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | human | internal/services/secret_scanner_test.go:423 | S13 test TestRedactTextHandlesLargeTexts exceeded its 30s limit under -race at load 16-22 (rounds 1-2). S82 changes no production Go code. Round 3: `make verify` re-run at load about 7 exits 0. Decision recorded by the fixer: the S13 follow-up (scale the limit under -race per ADR 0005, or move the timing check out of the race run) goes to the S13 owner. | fixed (decision recorded; verify exit 0) |
| F02 | minor | human | internal/assets/recipes/support/ticket-triage/RECIPE.md:25 | known_limits[0] differs from spec 4.4 so that R05/T05 hold. Decision recorded for the spec owner. | fixed (decision recorded) |
| F03 | minor | fixer | built/S82-recipe-library-expansion.md:18 | Keyword table missing from the built doc. | fixed |
| F04 | minor | fixer | internal/services/recipe_service_test.go:871 | Front-matter key order (R02) not tested. | fixed |
| F05 | minor | fixer | internal/services/recipe_service_test.go:917 | Edge-case numbering mixed spec and manifest ids. | fixed |
| F06 | nit | fixer | internal/services/recipe_service_test.go:917 | T03b comment overstated what it checks. | fixed |
| F07 | nit | fixer | internal/services/recipe_service_test.go:984 | Nested append and bare 60 in tests. | fixed |
| F08 | nit | fixer | internal/services/recipe_service_test.go:1197 | T11 wrong-version case did not check the typed error. | fixed |
| F09 | minor | fixer | internal/services/recipe_service_test.go:1188 | Comments cited manifest-only ids without M- prefix. | fixed |
| F10 | nit | fixer | internal/services/recipe_service_test.go:1188 | T11 too long; wrong-version asserts moved to T11b. | fixed |
| R3-F02 | minor | fixer | internal/services/recipe_service_test.go:1004 | Edge-id comments in T04, T05, T09, T11, T11b cited wrong ids. | fixed (comments corrected) |
| R3-F03 | minor | fixer | built/S82-recipe-library-expansion.md | Three renamed S14 tests were not mapped to the new names. | fixed ("Renamed S14 tests" section added; decision recorded for S14 owners) |
| R3-F04 | nit | human | specs/S82-recipe-library-expansion.tests.md:17 | Manifest has no T11b row and the E32/E34/E35 line is stale. The manifest may not be hand-edited. | open (nit; needs feature-tdd) |

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test-race (extra): passed
- test_e2e: passed
- cover: passed (total 92.3%, minimum 60%)
- test-sidecars (extra): passed (python 243 passed, 1 skipped; typescript passed)
- test-runtime (extra): passed
- lint: not run (golangci-lint is not installed)
- `make verify`: exit 0

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed, and `make verify` exits 0. One nit (R3-F04, manifest row for T11b) is open for feature-tdd. Lint is not run.
