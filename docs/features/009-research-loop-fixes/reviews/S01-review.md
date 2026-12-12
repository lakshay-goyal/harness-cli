# S01 review · Fail-soft quote check

Built in place, no branch and no commit (D1734). One review round: the `code-reviewer` persona ran as a general-purpose
agent on the S01 files only. The lead fixed the findings directly; the `code-fixer` agent was not launched, because
the fixes were small and the human is waiting.

## Findings
| id | severity | file:line | rule | failure scenario | fix | owner | status |
|----|----------|-----------|------|------------------|-----|-------|--------|
| F01 | major | internal/services/research/quote_verifier_service.go (judgeQuoteSupport, askJudge) | errors-and-validation: a failure is logged | After the judge abort was removed, the judge's error was thrown away. A codex that is not logged in gave exit 7 and no trace of why. | Each failed judge call now logs one Info line, `quote judge failed claim_id=… error_code=…`. It gives the error code only (`judge_verdict_malformed` for a bad verdict), so R11's single Warn line still holds. T13 asserts one line per failed call. D1736. | human → lead | fixed |
| F02 | minor | quote_verifier_service.go judgeQuoteSupport | testing | E09 after a stop had no test: moving the stop check above the cache lookup would pass every test. | New test `TestVerifyClaimsReusesAVerdictFromBeforeTheJudgeStop`. | fixer | fixed |
| F03 | minor | internal/apperrors/researcherrors/quote_verifier_errors.go:81 | comments match code | The doc comment of ErrQuoteVerificationAborted still says "the judge or the network is down". | Reword it to "the network is down (or no run id could be made)". | fixer | open: the file is outside S01's Owns list (D1734 in-place rule); hand to S03 or a docs pass |
| F04 | nit | quote_verifier_service_test.go T10/T11 | testing (E20) | No test said there is no count line on a cancel. | T11 now asserts no `judge_stopped` line on every cancel case. T10 is not needed: it has no judge errors. | fixer | fixed |
| F05 | nit | internal/apperrors/researcherrors/gap_errors.go | clarity | With K=1 the message says "1 claims". | Kept: the text is word for word from spec §4. | human | open (spec wording) |

Edge cases X01–X10 from edge-case-finder were triaged in the manifest and D1735. X05 is an accepted behaviour change: with the judge down, a monitor or bench recheck of a claim with 3+ sources now gives an unverified claim instead of exit 9.

## Checks (lead's run after the fixes)
- go build ./...: passed
- go vet ./... (and -tags e2e ./tests/e2e/): passed
- make fmt-check: passed
- go test ./... (84 packages): passed
- go test -race ./internal/services/research/ ./internal/adapters/ ./internal/apperrors/researcherrors/: passed
- go test -tags e2e ./tests/e2e/ -run 'TestResearchGoesOnToTheGapsWhenTheJudgeFailsForOneClaim|TestResearchWithAJudgeThatAlwaysFailsBlocksNamingTheJudge': passed. Before the fixes, 3 neighbouring research e2e tests also passed (TestResearchFacetsWithScriptedCoreWritesClaims, TestResearchResumesAfterAFailedFacet, TestResearchVerifiesQuotesWithoutPython).
- make lint: passed (0 issues)
- Coverage of changed lines (reviewer): every new helper is at 100%; VerifyClaims 95.2%; runGapAnalysis 93.5%
- Full e2e suite (make test-e2e): not run
- make verify: not run (by instruction: S02 follows, and a full verify runs after S03)
- Hash check of the uncommitted feature-008 files: unchanged

## Verdict
ready: 0 blockers and 0 majors open. Two items stay open: F03 is a minor comment outside Owns, and F05 is a nit in the spec wording. Built in place, so there is no merge (D1734). make verify has not run yet.
