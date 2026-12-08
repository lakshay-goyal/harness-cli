# S13 review

## Findings

| ID | Severity | Owner | Summary | Status |
|---|---|---|---|---|
| F01 | major | fixer | Group under a sensitive key was walked, not replaced whole (R14) | fixed (4bc3efc) |
| F02 | major | fixer | RedactText not idempotent; secret hidden only on second pass (R11) | fixed (4bc3efc) |
| F03 | major | human | Env-style names (DB_PASSWORD, AWS_SECRET_ACCESS_KEY, OPENAI_API_KEY, access_token) not redacted; rule 12 and R14 key list copied exactly from spec section 4 | open: code matches spec section 4; needs a spec amendment via feature-spec and a human decision. Not closed: no recorded decision settles it |
| F04 | major | human | Goroutines and sync.WaitGroup in logger test breach ADR 0005 | fixed: ADR 0005 amended (2026-12-09), test kept |
| F05 | minor | fixer | Package-level sensitiveKeyNames map | fixed |
| F06 | minor | fixer | Two copies of the sort-and-merge algorithm | fixed (logger.MergeSecretMatches) |
| F07 | nit | fixer | Built doc missing scannerEventRedactor bridge line | fixed |
| F08 | nit | fixer | Unexplained `<=` bound in findHighEntropyTokens | fixed |

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 89.2%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: typescript-sidecar, python-sidecar, typescript-runtime not run (no tests in those folders); test-race ran inside make verify and passed. Not checked: that the new tests fail without the fixes.

## Verdict

not ready. F03 (major, owner human) is still open. All required checks passed, but the spec needs an amendment so env-style credential names are redacted.
