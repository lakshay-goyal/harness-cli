# S13 review

## Findings

| ID | Round | Severity | Owner | Summary | Status |
|---|---|---|---|---|---|
| F01 | 1 | major | fixer | Group under a sensitive key was walked, not replaced whole (R14) | fixed (4bc3efc) |
| F02 | 1 | major | fixer | RedactText not idempotent; secret hidden only on second pass (R11) | fixed (4bc3efc) |
| F03 | 1, 2 | major | human | Env-style names (DB_PASSWORD, AWS_SECRET_ACCESS_KEY, OPENAI_API_KEY, access_token) not redacted; rule 12 and the R14 key list match spec section 4 exactly, but the spec falls short of PRD section 14 | open: needs a spec amendment via feature-spec and a human decision; no recorded decision settles it |
| F04 | 1, 2 | major | human | Goroutines and sync.WaitGroup in a logger test; the unattended fixer amended accepted ADR 0005 (outside the Owns cell) instead of a human deciding | open: round 2 reviewer says only a human ratifying it as a numbered decision closes it; otherwise revert the ADR and rewrite T30b sequentially |
| F05 | 1 | minor | fixer | Package-level sensitiveKeyNames map | fixed |
| F06 | 1 | minor | fixer | Two copies of the sort-and-merge algorithm | fixed (logger.MergeSecretMatches) |
| F07 | 1 | nit | fixer | Built doc missing scannerEventRedactor bridge line | fixed |
| F08 | 1 | nit | fixer | Unexplained `<=` bound in findHighEntropyTokens | fixed |
| F01 | 2 | major | fixer | RedactText not idempotent for a key glued to a Google key (R11) | fixed (b1b450f): RedactText loops, maxRedactionPasses = 4 |
| F02 | 2 | minor | fixer | Rules 10-12 skipped any value starting with the marker, leaking "password=[REDACTED]hunter2hunter2" | fixed (b1b450f): back to "equals the marker" |
| F05 | 2 | minor | fixer | logger.MergeSecretMatches sorted the caller's slice in place | fixed (b1b450f): works on a copy, built doc updated |
| F06 | 2 | nit | fixer | Test TestRedactingHandlerHidesGroupUnderSensitiveKey labelled T24 with no manifest row | open: needs feature-tdd to add a manifest row; the manifest must not be hand-edited |
| F01 | 3 | blocker | fixer | Log handler made one pass, so a key glued after a Google key leaked into logs (R13) | fixed (424473d): logger.RedactUntilStable used by handler and RedactText |
| F02 | 3 | major | fixer | maxRedactionPasses = 4 failed open; 5+ glued keys leaked and broke idempotence | fixed (424473d): cap 16, fails closed to the marker; T16 rows added |
| F03 | 3 | major | human | Same as round 1/2 F03 (env-style names) | open: needs spec amendment and human decision |
| F04 | 3 | major | human | Same as round 1/2 F04 (ADR 0005 amendment) | open: needs human ratification or revert |
| F05 | 3 | nit | fixer | Test comments T24, T28 point to missing manifest rows; concurrency test label | partly fixed: T30b label fixed; rest needs feature-tdd manifest rows (new tests need rows too) |

Note: round 2 ids F01-F06 repeat the round 1 ids; the Round column tells them apart.

## Checks

- fmt_check: passed
- vet: passed
- build: passed
- test: passed
- test_e2e: passed
- cover: passed (total 89.2%, minimum 60%)
- lint: not run (golangci-lint is not installed)
- extra: test-race ran inside make verify and passed; typescript-sidecar, python-sidecar and typescript-runtime not run (no tests in those folders). make verify exit 0.

## Verdict

not ready (round 3). Two majors are still open, both owner human: F03 (env-style credential names, needs a spec decision) and F04 (ADR 0005 amendment, needs human ratification or a revert). All required checks passed.
