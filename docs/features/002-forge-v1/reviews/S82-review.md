# S82 review (round 1)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | human | internal/services/secret_scanner_test.go:422 | `make verify` stops at test-race: S13 test TestRedactTextHandlesLargeTexts exceeds its 30s limit under load (about 21). S82 touches no scanner code. Outside the Owns cell; not weakened. Needs an idle re-run or an S13 follow-up to scale the limit under -race (ADR 0005). | open |
| F02 | minor | human | internal/assets/recipes/support/ticket-triage/RECIPE.md:25 | known_limits[0] differs from spec §4.4 so that R05/T05 hold. Recorded as a decision for the spec owner to amend. | fixed (decision recorded) |
| F03 | minor | fixer | built/S82-recipe-library-expansion.md:18 | Keyword table missing from the built doc. | fixed |
| F04 | minor | fixer | internal/services/recipe_service_test.go:871 | Front-matter key order (R02) not tested. | fixed |
| F05 | minor | fixer | internal/services/recipe_service_test.go:917 | Edge-case numbering mixed spec and manifest ids. | fixed |
| F06 | nit | fixer | internal/services/recipe_service_test.go:917 | T03b comment overstated what it checks. | fixed |
| F07 | nit | fixer | internal/services/recipe_service_test.go:984 | Nested append and bare 60 in tests. | fixed |
| F08 | nit | fixer | internal/services/recipe_service_test.go:1197 | T11 wrong-version case did not check the typed error. | fixed |

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test-race (extra): failed. TestRedactTextHandlesLargeTexts took 48.18s against 30s, load average about 21. Every other package passed.
- test_e2e: passed
- test-sidecars (extra): passed (run on its own)
- test-runtime (extra): passed (run on its own)
- cover: passed, total 92.3% (minimum 60%)
- lint: not run (golangci-lint is not installed)
- `make verify`: exit 2 at test-race; the later checks were run one by one.

## Verdict

not ready. F01 (major) is open: `make verify` does not exit 0 because of the S13 timing test under machine load, not because of S82. All other required checks passed. Re-run `make verify` on an idle machine, or open an S13 follow-up to scale the limit under -race.
