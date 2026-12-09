# S23 review (lint-policy-rules)

## Findings

| ID | Severity | Owner | File | Summary | Status |
|---|---|---|---|---|---|
| F01 | blocker | fixer | internal/services/lintrules/external_write_rule_test.go:227 | T23 case "now( inside a longer word" used a key without "now(". | fixed (key now "renow(row_id)", expectation unchanged) |
| F02 | minor | fixer | internal/services/lintrules/secrets_rule.go:141 | Blank NodeID for nodes[i].id was inconsistent and unrecorded. | fixed (all L0-05 findings of such a node blank; decision recorded; pinned by T10/T30) |
| F03 | minor | fixer | internal/services/lintrules/autonomy_gate_rule.go:181 | L0-04 missed an ungated write when the first duplicate id was a human node. | fixed (fails closed; 2 new T24 cases) |
| F04 | nit | fixer | internal/services/lintrules/autonomy_gate_rule.go:63 | Nil-spec return in checkDraftOnlyWrites untested. | fixed (new T26 case) |
| F05 | nit | fixer | internal/services/lintrules/rate_limit_claim_rule.go:114 | Message hard-coded 12 months. | fixed (uses platformClaimMaxAgeMonths) |

Round 1: 5 findings, 5 fixed, 0 disputed, 0 open.

## Checks

From the lead's own run of `make verify` (exit 0):

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 90.5%, minimum 60%; lintrules 99.8%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar passed; python-sidecar passed (227 passed, 1 skipped); typescript-runtime not run (no tests in that folder)

## Verdict

ready. 0 blockers and 0 majors open, and fmt_check, vet, build, test, test_e2e and cover all passed. Lint was not run.
