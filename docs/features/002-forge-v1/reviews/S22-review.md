# S22 review (cost-projection-pricing)

## Findings

Round 1 (reviewer), fixer commit 1ef5989.

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/assets/pricing_assets_test.go:31 | go vet bools check broke the assets test package | fixed |
| F02 | major | fixer | internal/services/cost_service.go:222 | startAssumptions ignored a LoadZone error and loaded the zone twice | fixed (zone loaded once, decision recorded) |
| F03 | minor | fixer | internal/services/cost_service_projection_test.go:463 | T34 name says the opposite of the real window; helper used a different window | helper window fixed; T34 rename open (manifest owned by feature-tdd) |
| F04 | minor | human | internal/services/lintrules/cost_budget_rule.go:21 | stale-price warning hard-codes 365 days | disputed: spec section 4.7 fixes the message text with 365 days and tests assert it; decision recorded |
| F05 | minor | fixer | internal/services/lintrules/cost_budget_rule.go:18 | integer percent used instead of the 0.8 ratio, undocumented | fixed (decision recorded) |
| F06 | nit | fixer | internal/services/cost_service_guards.go:187 | unprefixed package-level helper names | fixed (cost prefix) |
| F07 | nit | fixer | internal/services/lintrules/cost_budget_rule.go:59 | inline checks in feature functions | fixed (helpers extracted) |
| F08 | minor | fixer | internal/services/cost_service_projection_test.go:142 | tests ignored errors | fixed |

Open: F03 rename only (minor, no blocker or major).

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 89.9%, minimum 60%)
- lint: NOT RUN (golangci-lint is not installed)
- extra: python-sidecar passed (227 passed, 1 skipped); typescript-runtime NOT RUN (no tests)

## Verdict

ready. 0 blockers and 0 majors open; fmt_check, vet, build, test, test_e2e and cover all passed. Follow-up: rename T34 via feature-tdd; lint not run.
