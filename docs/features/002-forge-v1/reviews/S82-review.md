# S82 review (round 2)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | major | human | internal/services/secret_scanner_test.go:423 | `make verify` stops at test-race: S13 test TestRedactTextHandlesLargeTexts exceeds its 30s limit under parallel-wave load (32-42s, load 16-30). S82 touches no scanner code; the test is outside the Owns cell and was not changed. Needs an idle re-run or an S13 follow-up (scale the limit under -race per ADR 0005, or move the timing check out of the race run). Fixer proposed a decision, not yet recorded. | open |
| F02 | minor | human | internal/assets/recipes/support/ticket-triage/RECIPE.md:25 | known_limits[0] differs from spec 4.4 so that R05/T05 hold. Decision recorded for the spec owner to amend. | fixed (decision recorded) |
| F03 | minor | fixer | built/S82-recipe-library-expansion.md:18 | Keyword table missing from the built doc. | fixed |
| F04 | minor | fixer | internal/services/recipe_service_test.go:871 | Front-matter key order (R02) not tested. | fixed |
| F05 | minor | fixer | internal/services/recipe_service_test.go:917 | Edge-case numbering mixed spec and manifest ids. | fixed (round 2: remaining M- prefixes in T01, T06, T07, T11 completed) |
| F06 | nit | fixer | internal/services/recipe_service_test.go:917 | T03b comment overstated what it checks. | fixed |
| F07 | nit | fixer | internal/services/recipe_service_test.go:984 | Nested append and bare 60 in tests. | fixed |
| F08 | nit | fixer | internal/services/recipe_service_test.go:1197 | T11 wrong-version case did not check the typed error. | fixed |
| F09 | minor | fixer | internal/services/recipe_service_test.go:1188 | (round 2 F02) Four comments still cited manifest-only ids without the M- prefix. | fixed |
| F10 | nit | fixer | internal/services/recipe_service_test.go:1188 | (round 2 F03) T11 about 52 lines, four behaviours; wrong-version asserts moved to new T11b. | fixed |

## Checks

- fmt_check: passed (inside make verify)
- vet: passed (inside make verify)
- build: passed (inside make verify)
- test: passed (inside make verify)
- test-race (extra): failed. TestRedactTextHandlesLargeTexts took 32.56s against 30s, load average about 16-22. Every other package passed.
- test_e2e: passed (run on its own; cached)
- cover: passed, total 92.3% (minimum 60%), run on its own
- test-sidecars (extra): passed (python 243 passed, 1 skipped; typescript passed), run on its own
- test-runtime (extra): passed, run on its own
- lint: not run (golangci-lint is not installed)
- `make verify`: exit 2 at test-race; the later checks were run one by one.

## Verdict

not ready. F01 (major, owner human) is still open: `make verify` does not exit 0 because of the S13 timing test under machine load, not because of S82. No decision is recorded in decisions.md yet. All other required checks passed. Re-run `make verify` on an idle machine, or the orchestrator records the proposed decision and opens an S13 follow-up.
