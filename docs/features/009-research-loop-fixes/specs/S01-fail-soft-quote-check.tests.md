# S01 · Test manifest (feature-tdd)

Written by `feature-tdd` on 2026-12-13, in place (D1734). Red state recorded before any production change.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R01 | TestCodexJudgeIsNeverGivenTheRequestedModel | internal/adapters/judge_adapter_factory_test.go | red: assertion, codex command ends with `--model deepseek/deepseek-v4.1-flash` |
| T02 | R02 | TestCoreFallbackJudgeKeepsTheRequestedModel | internal/adapters/judge_adapter_factory_test.go | green now: regression guard ("as today", E12, E13); must stay green |
| T03 | R03 | existing helperModelName tests + model check in TestCheckClaimJudgesAFoundQuoteWithTheFixedRubric | internal/app/app_wave_three_test.go, internal/services/research/quote_verifier_service_test.go | unchanged regression guards (research package red only by compile error of other rows) |
| T04 | R04 | TestVerifyClaimsMarksAJudgeFailureOnItsClaimAndGoesOn | internal/services/research/quote_verifier_service_test.go | red: compile error, `Claim.UncheckedReason` undefined |
| T05 | R04 | TestVerifyClaimsStopsAskingTheJudgeAfterThreeFailuresInARow | internal/services/research/quote_verifier_service_test.go | red: compile error (same); replaces subtest "the judge fails for 3 sources in a row" |
| T06 | R04 | TestVerifyClaimsAbortsWhenTheJudgeOrNetworkIsDown / "a judge success resets the count" | internal/services/research/quote_verifier_service_test.go | red: compile error (same); extended with reasons and call count |
| T07 | R04 | TestVerifyClaimsAfterAJudgeStopStillRejectsMissingQuotes | internal/services/research/quote_verifier_service_test.go | red: compile error (same) |
| T08 | R04 | TestCheckClaimSetsTheUncheckedReasonOnlyForAJudgeError | internal/services/research/quote_verifier_service_test.go | red: compile error (same); rows E03, E04, E05, E18, plus edge X10 (old reason on a now-rejected claim) and "supported + judge_error" |
| T09 | R05 | TestVerifyClaimsSavesEachClaimAsSoonAsItIsChecked | internal/services/research/quote_verifier_service_test.go | red: compile error (same) |
| T10 | R05 | TestVerifyClaimsKeepsEarlierClaimsWhenASaveFails | internal/services/research/quote_verifier_service_test.go | red: compile error (same); row "claims save fails" of TestVerifyClaimsReturnsPageCacheErrorsWithoutSaving kept |
| T11 | R07 | TestVerifyClaimsStopsOnCancellationAndKeepsCheckedClaims | internal/services/research/quote_verifier_service_test.go | red: compile error (same); replaces TestVerifyClaimsStopsOnCancellationWithoutSaving |
| T12 | R08 | TestVerifyClaimsAbortsWhenTheJudgeOrNetworkIsDown / "five network failures with no success" | internal/services/research/quote_verifier_service_test.go | red: compile error (same); rewritten to E08 |
| T13 | R11 | TestVerifyClaimsLogsOneWarnLineWithTheJudgeErrorCount + TestQuoteVerifierLogsStatusesButNeverPageText / "one warn line per network stop and no count line" | internal/services/research/quote_verifier_service_test.go | red: compile error (same); the abort subtest is rewritten to the network stop (E20) |
| T14 | R10 | TestGapErrorsHaveTheirExitCodesAndMessages (2 new rows) | internal/apperrors/researcherrors/gap_errors_test.go | red: compile error, `NewErrNoVerifiedClaimsAfterJudgeFailures` undefined |
| T15 | R10 | TestAnalyzeGapsWithOnlyJudgeErrorsBlocksResearchNamingTheJudge | internal/services/research/gap_service_test.go | red: compile error, `UncheckedReason` / `ClaimUncheckedReasonJudgeError` / `ClaimsJudgeCouldNotCheck` undefined |
| T16 | R10 | TestAnalyzeGapsWithNoVerifiedClaimsBlocksResearchWithoutCallingTheAgent (existing) | internal/services/research/gap_service_test.go | unchanged regression guard (package red only by compile error) |
| T17 | R16 | TestRunFacetsWhenEveryFacetIsDoneCallsNoResearcher | internal/services/research/research_facet_service_test.go | regression guard of today's behaviour (research_facet_service.go:193-196); package red only by compile error |
| T18 | R09, R12 | TestResearchGoesOnToTheGapsWhenTheJudgeFailsForOneClaim | tests/e2e/research_fail_soft_e2e_test.go | red: assertion, no `unchecked_reason` on the claim and no warn line (exit was already 0) |
| T19 | R10 | TestResearchWithAJudgeThatAlwaysFailsBlocksNamingTheJudge | tests/e2e/research_fail_soft_e2e_test.go | red: assertion, exit 9 (`quote verification stopped: the judge failed 3 times in a row`), expected 7 |

## Edge cases from edge-case-finder (X01–X10) folded into the plan

| id | edge case | decision |
|---|---|---|
| X01 | a judge_error verdict is cached per run and replayed to a duplicate claim text+quote+URL | covered by design: E09 "judged once, also after a stop"; no new row |
| X02 | cancel after the judge stop while pages come from the cache | out of scope: the next claim's start check (quote_verifier_service.go:229) catches it; the last claim saved was fully checked |
| X03 | no judge at all (codex and core missing) | covered by T19 path: every claim judge_error, exit 7 naming the judge |
| X04 | load-bearing claim: one supported + one judge_error source ends single_source with no reason | out of scope by D1720 (reason only on unverified) |
| X05 | monitor/bench CheckClaim with judge down no longer errors on a 3+ source claim | accepted consequence of D1710 (fail-soft); same as today for 1–2 sources; noted for the review |
| X06 | codex usage now reports `codex-default` | expected by D1722 (06-context.md) |
| X07 | the 3rd failure is the last call: judge_stopped=true | pinned by T13 row "three judge failures stop the judge" (spec §4 definition) |
| X08 | gap K counts any claim with the reason | by construction the reason exists only on unverified claims (D1720); no new row |
| X09 | repeated ids already in the saved file | out of scope: pre-existing merge behaviour, unchanged |
| X10 | an old reason copied onto a claim that now ends rejected | new T08 row "an old judge error on a claim now rejected is cleared" |
