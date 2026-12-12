# S03 · Test manifest (feature-tdd)

Written by `feature-tdd` on 2026-12-13, in place (D1734). Red state recorded before any production change.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R13 | TestResearchStepFailedSaysWhatIsDoneAndKeepsTheCauseExitCode | internal/apperrors/agenterrors/agent_errors_test.go (new) | red: compile error, `NewErrResearchStepFailed` / `ErrResearchStepFailed` undefined |
| T02 | R15 | TestRunResearchFromScratchAsksBeforeWipingAndNoKeepsEverything | internal/services/agent/agent_research_test.go (new) | red: compile error, `researchKeptResult` undefined (package does not build) |
| T03 | R15 | TestRunResearchFromScratchYesWipesThenRuns | internal/services/agent/agent_research_test.go | red: compile error (same package) |
| T04 | R15 | TestRunResearchFromScratchWithClosedInputWipesNothing | internal/services/agent/agent_research_test.go | red: compile error (same package) |
| T05 | R15 | TestRunResearchSchemaSaysFromScratchIsOnlyForThePerson | internal/services/agent/agent_research_test.go | red: compile error (same package) |
| T06 | R16 | TestRunResearchRetryNeverResetsTheFacets | internal/services/agent/agent_research_test.go | red: compile error (same package); behaviour already holds today (regression guard) |
| T07 | R06 | TestRunResearchSendsOnlyUncheckedClaimsToTheVerifier | internal/services/agent/agent_research_test.go | red: compile error (same package); behaviour already holds today (regression guard) |
| T08 | R13 | TestRunResearchNamesTheStepThatFailed | internal/services/agent/agent_research_test.go | red: compile error (`agenterrors.ErrResearchStepFailed`, advice constants undefined); 6 rows: network down, quote check cancelled, judge could not check, no verified claim and no judge failure, gap analysis failed otherwise, facets failed |
| T09 | R14 | TestRunResearchFailureAdviceNeverTellsTheAgentToUseFromScratch | internal/services/agent/agent_research_test.go | red: compile error (same); over every T08 row |
| T10 | R08 | row "network down" of TestRunResearchNamesTheStepThatFailed | internal/services/agent/agent_research_test.go | red: compile error (same) |
| T11 | R10 | row "judge could not check" of TestRunResearchNamesTheStepThatFailed | internal/services/agent/agent_research_test.go | red: compile error (same) |
| T12 | R09, R11 | TestRunResearchReturnsCountsAndTheGapAnalysis | internal/services/agent/agent_research_test.go | red: compile error (same); also asserts `next` comes before `gap_analysis` (edge X03, D1739) |
| T13 | R18, R19 | TestAgentDoesNotLoopResearchWhenTheJudgeFails | tests/e2e/research_loop_e2e_test.go (new) | red: assertion, the second result is the bare S01 error ("the judge could not check 6 claims …"), not the S03 advice "judge could not check the claims"; the refusal of the third call (S02) and the claim checks already pass |
| T14 | R15 (edge X10) | TestRunResearchWithBadArgumentsAsksAndRunsNothing | internal/services/agent/agent_research_test.go | red: compile error (same package); behaviour already holds today (regression guard) |

T13 note: the seed `waveNineResearchProject` holds one verified claim from an earlier run
(`waveFiveSaveTodayClaims`). The test removes `research/claims.jsonl` after seeding, because the 2026-12-13 run
started with no claims; with that claim kept the gap analysis runs and fails on its own (D1738).

## Edge cases from edge-case-finder (X01–X14) folded into the plan

| id | edge case | decision |
|---|---|---|
| X01 | yes → wipe → a later step fails → retry without from_scratch returns the old `gaps.json` (ResetFacets keeps gaps.json and reference.json) | out of scope, open for the human (D1740): the fix belongs in `ResetFacets` (research_facet_service.go:274-287), outside S03's Owns; spec §4 step 6 fixes refresh to `from_scratch` |
| X02 | gaps saved with judge_error claims, judge fixed later, retry does not re-analyse | out of scope, open for the human (D1740): the same refresh rule; run_research succeeded, so the agent goes on to decide_gaps |
| X03 | success JSON over 12000 characters cuts `next` | new assertion in T12; `next` and the counts come before `gap_analysis` (D1739) |
| X04 | corrupt `claims.jsonl` | out of scope: rare; reported as a `quote check` failure; S02's stop bounds the retries (D1740) |
| X05 | a quote-check failure that repeats every time (bad input, disk full) gets "retry" advice | out of scope: spec §4 `quoteCheckAdvice`; S02's stop bounds the retries (D1740) |
| X06 | alternating failure and from_scratch "no" resets the S02 count | out of scope: the person answers every "no", so they are in the loop (D1740) |
| X07 | `ResetFacets` fails after a yes | returned bare like the other errors before the first research step (spec D10); a half-done reset is S01's area (D1738) |
| X08 | answers `y`, blank, other text | covered: the terminal prompter turns them into `yes` / the default `no` / `ErrTooManyInvalidAnswers` (a prompter error, as T04) |
| X09 | Esc while the confirm is on screen | covered by T04 (`ErrPromptInputClosed`) |
| X10 | bad arguments | new row T14 |
| X11 | yes, then `StartPhase` fails | accepted: the error is bare and nothing is wiped (spec D02, D10) |
| X12 | `BlockPhase` fails while blocking for no verified claims | out of scope: S01's gap service |
| X13 | `StartPhase` on every retry counts a resume | out of scope: today's behaviour, unchanged by S03 |
| X14 | exit code of a wrapped cause | covered by T01 |

Edge-case-finder was run as a general-purpose agent with the `.claude/agents/edge-case-finder.md` persona; the tests
were written by the lead with the test-writer persona (agent not launched, speed, as in S01 and S02). Only the four
test files above changed in this stage (hash snapshot).
