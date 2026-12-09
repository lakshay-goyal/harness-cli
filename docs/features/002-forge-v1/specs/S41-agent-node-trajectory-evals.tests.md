# S41 test manifest

All rows are red now: `go test ./internal/services/` fails with `red: compile (undefined: AgentTrajectory, TrajectoryStep, Subgoal, TrajectoryEvalService, ...)`;
the apperrors (`ErrTrajectory*`) and assets (`SubgoalAttributionRubricMarkdown`, `TrajectoryVerdictSchemaJSON`) types are missing too.
T17 is an e2e row handed to wire-wave-5 (tests/e2e/wave_05_e2e_test.go); S41 writes no e2e test.
Test code was also type-checked against throwaway stubs in a scratch copy (not committed): it compiles, and every behaviour test then fails.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R05, E06, E07 | TestTrajectoryFromEventsKeepsOneRunsStepsInOrder, TestTrajectoryFromEventsRejectsMalformedKeptEvents | internal/services/trajectory_checks_test.go | red: compile (undefined: AgentTrajectory) |
| T02 | R07, E08 | TestCheckToolAllowlistFlagsEachCallOutsideTheAllowlist | internal/services/trajectory_checks_test.go | red: compile |
| T03 | R08, E09, E10 | TestCheckStepCapFailsOverCapMaxTurnsAndBudget, TestCheckStepCapMessageNamesCountAndCap | internal/services/trajectory_checks_test.go | red: compile |
| T04 | R09, E11, E12 | TestCheckRepeatedToolCallsFailsTheThirdIdenticalCall, TestCanonicalToolInputSortsKeysAndKeepsNonJSONAsText | internal/services/trajectory_checks_test.go | red: compile |
| T05 | R10, E13, E14 | TestCheckOutcomeUsesOnlyTheFinalStateChecks | internal/services/trajectory_checks_test.go | red: compile |
| T06 | R11, E18 | TestSubgoalsForListsCoveredCriteriaRequiredFieldsAndRecovery, TestSubgoalsForNodeWithoutCoversOrOutSchemaHasOnlyRecovery | internal/services/trajectory_checks_test.go | red: compile |
| T07 | R12, E16 | TestSegmentToolCallIndexesSplitsIntoTwenties | internal/services/trajectory_checks_test.go | red: compile |
| T08 | R01, R02, R03, E01-E03 | TestEvaluateAgentNodeRejectsBadInputWithTypedErrors, TestEvaluateAgentNodeLogsAnUnreadableIntentAtErrorLevel | internal/services/trajectory_eval_service_test.go | red: compile |
| T09 | R04, R20, E04, E05 | TestEvaluateAgentNodeWithSourceErrorOrNoTrajectoriesFailsClosed, TestNewNoTrajectorySourceReturnsNothing | internal/services/trajectory_eval_service_test.go | red: compile |
| T10 | R06, R16, E21 | TestEvaluateAgentNodeLeavesInfraTrajectoriesOutOfRates | internal/services/trajectory_eval_service_test.go | red: compile |
| T11 | R12, E15, E16, E25 | TestEvaluateAgentNodeJudgesEachSegmentWithContextAndRubric, TestEvaluateAgentNodeDoesNotJudgeFailedOrZeroCallTrajectories | internal/services/trajectory_eval_service_test.go | red: compile |
| T12 | R13, E17 | TestEvaluateAgentNodeRetriesInvalidVerdictsOnceThenMarksInfra | internal/services/trajectory_eval_service_test.go | red: compile |
| T13 | R14, R15 | TestEvaluateAgentNodeComputesRatesAndWaste | internal/services/trajectory_eval_service_test.go | red: compile |
| T14 | R16, R17, E18-E20, E22, E23 | TestTrajectoryThresholdsFailClosed, TestEvaluateAgentNodeKeepsOnlyTheFirstTwentyFailures | internal/services/trajectory_eval_service_test.go | red: compile |
| T15 | R18, E24 | TestEvaluateAgentNodeStopsWhenTheContextIsCancelled | internal/services/trajectory_eval_service_test.go | red: compile |
| T16 | R19 | TestTrajectoryAssetsAreEmbeddedAndStrict | internal/services/trajectory_eval_service_test.go | red: compile (assets.SubgoalAttributionRubricMarkdown undefined) |
| T17 | R04, R17 | (e2e, handed to wire-wave-5) | tests/e2e/wave_05_e2e_test.go | not written here |
| T18 | R01, R02 (edge E01, E02) | TestEvaluateAgentNodeIdRegexIsAnchoredAndLongIdsAreNotFound | internal/services/trajectory_eval_service_test.go | red: compile |
| T19 | R04 (edge E15, repeatability) | TestEvaluateAgentNodeCallsTheSourceOnceAndIsRepeatable | internal/services/trajectory_eval_service_test.go | red: compile |
| T20 | R04, R18 (edge E13) | TestEvaluateAgentNodeSourceCancelIsCancelledNotInfra | internal/services/trajectory_eval_service_test.go | red: compile |
| T21 | R03 (edge E08) | TestEvaluateAgentNodeTreatsCorruptIntentAsLoadFailure | internal/services/trajectory_eval_service_test.go | red: compile |
| T22 | R05 (edge E17, E19) | TestTrajectoryFromEventsWithoutRunFinishedAndIgnoredMalformedData | internal/services/trajectory_checks_test.go | red: compile |
| T23 | R08 (edge E23) | TestCheckStepCapZeroMeansNoCallCountCap | internal/services/trajectory_checks_test.go | red: compile |
| T24 | R09 (edge E26, E27) | TestCheckRepeatedToolCallsGivesOneFailurePerKey | internal/services/trajectory_checks_test.go | red: compile |
| T27 | R13 (edge E35) | TestEvaluateAgentNodeRejectsEveryKindOfBadVerdict | internal/services/trajectory_eval_service_test.go | red: compile |
| T28 | R15 (edge E36, E38) | TestEvaluateAgentNodeAddsJudgeCostOfAllAttemptsAndFallback | internal/services/trajectory_eval_service_test.go | red: compile |
| T29 | R18 (edge E37) | TestEvaluateAgentNodeCancelBeforeJudgingAndJudgeCancelAreNotRetried | internal/services/trajectory_eval_service_test.go | red: compile |
| T30 | R14, R15 (edge E39) | TestEvaluateAgentNodeCountsUsefulStepsOnlyOverJudgedCalls | internal/services/trajectory_eval_service_test.go | red: compile |
| T31 | R07 (edge E20, E22, E41) | TestCheckToolAllowlistEmptyListAndOddToolNames | internal/services/trajectory_checks_test.go | red: compile |
| T33 | R11 (edge E10, E11) | TestSubgoalsForRemovesDuplicatesAndIgnoresMissingSchemaAndCriteria | internal/services/trajectory_checks_test.go | red: compile |

## Edge-case decisions (step 2)

| edge | decision |
|---|---|
| E01 (newline, unicode) | new row T18 |
| E02 (1000-char id) | new row T18 |
| E03, E05, E06, E07 | covered by T08 (E05 order: kind error wins over missing intent, a T08 case) |
| E04 | covered by T08 (spec error unchanged) |
| E08 (corrupt intent) | new row T21 |
| E09, E12, E14, E16, E21, E22, E23(count), E24 | covered by existing rows |
| E10, E11 (duplicate covers/fields, missing out schema) | new row T33 |
| E13 (source cancel) | new row T20 |
| E15 (source once, repeatable) | new row T19 |
| E17 (no run_finished, ignored malformed data) | new row T22; empty StopReason is not a completed run (no decision beyond that: not asserted in service) |
| E18 (last/first wins) | covered by T01 |
| E19 (malformed shapes, position) | T01 table (`"x"`, null, array, empty); position decided 1-based |
| E20, E22 (empty name/allowlist, exact bytes) | new row T31 |
| E21 (duplicate ToolUseID, orphan results) | out of scope: R09 only looks at the result of the previous identical call; behaviour on ambiguous ids is left to the builder |
| E23 (step_cap 0) | new row T23 (0 = no call-count cap, max_turns still fails) |
| E25 (max_turns and over cap) | folded into T03 table: one failure |
| E26, E27 (non-JSON/null input, one failure per key, interrupted streaks) | new row T24 plus T04/CanonicalToolInput cases |
| E28 (Checked with zero checks) | folded into T05: unknown |
| E29, E30, E31, E42 | covered by T05, T10, T11, T10 |
| E32 (20/21/40 boundaries) | folded into T07 |
| E33 (missing result, non-JSON input in materials) | out of scope beyond T11 (rune cut and object input are tested) |
| E34 (judge RunID) | T11 (pattern, unique per segment) and T27 (retry differs) |
| E35 | new row T27 |
| E36, E38 (cost, fell back) | new row T28 |
| E37 | new row T29 |
| E39 | new row T30 |
| E40 (out-of-range thresholds) | out of scope: S05 spec validation owns threshold ranges |
| E41 (%q safety) | T31; duplicate run ids out of scope |
