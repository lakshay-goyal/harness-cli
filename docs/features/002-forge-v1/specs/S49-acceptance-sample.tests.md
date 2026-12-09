# S49 · Acceptance sample: test manifest

Written by feature-tdd. Every Go row is red: its package does not compile because the production names do not exist yet.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R05,R08 | TestCollectAcceptanceReadsTheRunOnlyThroughTheSimulationOutputReader | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T02 | R15 | TestSelectAcceptanceSamplesIgnoresTranscriptEventsWithUndecodableData | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T03 | R09 | TestFindAcceptanceLabelsRejectsUnknownFields | internal/repositories/acceptance_repository_test.go | red: compile (undefined: models.AcceptanceLabel, AcceptanceDecodeError, NewAcceptanceRepository) |
| T04 | R23 | TestAppendAcceptanceLabelsWritesOneLinePerLabelInOneCall | internal/repositories/acceptance_repository_test.go | red: compile (undefined: models.AcceptanceLabel, AcceptanceDecodeError, NewAcceptanceRepository) |
| T05 | R10,R23 | TestAcceptanceRepositoryReturnsStoreErrorsUnchanged | internal/repositories/acceptance_repository_test.go | red: compile (undefined: models.AcceptanceLabel, AcceptanceDecodeError, NewAcceptanceRepository) |
| T06 | R11 | TestSelectAcceptanceSamplesSetsTargetFromStrata | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T07 | R12 | TestSelectAcceptanceSamplesSharesQuotasAndRedistributesSpare | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T08 | R13 | TestSelectAcceptanceSamplesSpreadsPicksWithTheSeedOffset | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T09 | R13 | TestSelectAcceptanceSamplesOrdersRepresentativesByLedgerThenEdges | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T10 | R14 | TestSelectAcceptanceSamplesPicksEdgesInRuleOrder; TestSelectAcceptanceSamplesFailedFireEdgeFields | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T11 | R14,R15 | TestSelectAcceptanceSamplesFindsFaultedFiresThroughFireStarted | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T12 | R14 | TestSelectAcceptanceSamplesSkipsEdgeCandidatesAlreadyChosen | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T13 | R16 | TestSelectAcceptanceSamplesReturnsNothingForAnEmptyRun | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T14 | R04 | TestCollectAcceptanceWithNilPrompterReturnsInvalidInput | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T15 | R03 | TestCollectAcceptanceRejectsMalformedRunIDs | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T16 | R01,R02 | TestCollectAcceptanceUsesTheL3RunOfTheLatestReport | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T17 | R05,R06,R07 | TestCollectAcceptanceRefusesMissingCorruptOrAbortedRuns | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T18 | R09,R10 | TestCollectAcceptanceMapsDecodeAndReadErrors | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T19 | R16 | TestCollectAcceptanceWithNothingToReviewReturnsNoSamples | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T20 | R17,R19 | TestCollectAcceptanceShowsWhatWouldHappenInTheRunTimeZone | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T21 | R18 | TestCollectAcceptanceRedactsAndCapsShownAndSavedText | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T22 | R19 | TestCollectAcceptanceStartsTheSimulatePhaseOnlyWhenNotRunning | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T23 | R20,R21 | TestCollectAcceptanceAsksVerdictReasonAndDecisionQuestions | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T24 | R20,R22 | TestCollectAcceptanceStopsWithoutSavingWhenCancelledOrPromptFails | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T25 | R23 | TestCollectAcceptanceSavesEveryLabelOfTheSessionOnce | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T26 | R23,R26 | TestCollectAcceptanceReturnsSavingErrorWhenAppendFails | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T27 | R24 | TestCollectAcceptanceApprovesTheGateAndCompletesTheSimulatePhase | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T28 | R25 | TestCollectAcceptanceRejectedReturnsResultAndSimulationRejected | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T29 | R24 | TestCollectAcceptanceReturnsGateErrorsUnchangedAfterSaving | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T30 | R26 | TestCollectAcceptanceLogsCountsButNoOutputText | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T31 | R27 | TestAcceptCommandUsesTheAnswerFilePrompterWithAnswersFlag | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |
| T32 | R27 | TestAcceptCommandUsesTheTerminalPrompterWithoutAnswers | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |
| T33 | R28 | TestAcceptCommandPrintsTheResultLines | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |
| T34 | R25,R28 | TestAcceptCommandPrintsResultAndExitsSevenWhenRejected | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |
| T35 | R29 | TestAcceptCommandWithMissingAnswerFileExitsNotFound | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |
| T36 | R01,R23,R24 | (e2e, handed to wire-wave-6: tests/e2e/wave_06_e2e_test.go) | tests/e2e/wave_06_e2e_test.go | not written here (handed to wire-wave-6; e2e file owned by it) |
| T37 | R25 | (e2e, handed to wire-wave-6: tests/e2e/wave_06_e2e_test.go) | tests/e2e/wave_06_e2e_test.go | not written here (handed to wire-wave-6; e2e file owned by it) |
| T38 | R03 (E-A03) | TestCollectAcceptanceRejectsAMalformedRunIDFromTheReport | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T39 | R02,R10 (E-A04,E-A05) | TestCollectAcceptanceReportsAnUnreadableVerifyReportAsLoadingError | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T40 | R02 (E-A06,E-A07) | TestCollectAcceptanceTreatsReportsWithoutAUsableL3RunAsNoSimulationRun | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T41 | R03,R04 (E-A08) | TestCollectAcceptanceChecksTheRunIDBeforeThePrompter | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T42 | R07 (E-A09,E-A10) | TestCollectAcceptanceRefusesEveryNonCompletedStatus | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T44 | R12 (E-A12,E-A14,E-A15) | TestSelectAcceptanceSamplesEndsWhenQuotasAreZeroOrStrataAreFull | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T45 | R11 (E-A16) | TestSelectAcceptanceSamplesKeepsStrataWithJoinedLookalikeNamesApart | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T47 | R14 (E-A18,E-A19) | TestSelectAcceptanceSamplesIgnoresUnusableDuplicateKeys | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T48 | R14 (E-A20) | TestSelectAcceptanceSamplesNeverChoosesTheSameEntryTwiceAsEdge | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T49 | R17,R18 (E-A21,E-A22) | TestCollectAcceptanceHandlesEmptyNullAndSpacedPayloads | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T50 | R14 (E-A23) | TestSelectAcceptanceSamplesComparesPayloadsByCompactBytes | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T51 | R18 (E-A24) | TestCollectAcceptancePreviewStaysValidUTF8ForMultiByteText | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T52 | R18 (E-A25) | TestCollectAcceptanceRedactsBeforeTruncating | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T53 | R20,R23 (E-A27) | TestCollectAcceptanceRefusesABlankReason | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T54 | R20,R21 (E-A28,E-A29) | TestCollectAcceptanceRefusesUnknownVerdictAndDecisionValues | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T57 | R15 (E-A34) | TestSelectAcceptanceSamplesMatchesFaultedFireToAnyFireStartedRunID | internal/services/acceptance_sample_selector_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T58 | §4.3 (E-A35) | TestFindAcceptanceLabelsLineEndingsAndBlankLines | internal/repositories/acceptance_repository_test.go | red: compile (undefined: models.AcceptanceLabel, AcceptanceDecodeError, NewAcceptanceRepository) |
| T60 | R23 (E-A36,E-A37) | TestCollectAcceptanceNumbersTheSessionFromThisRunOnly | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T62 | R24,R25 (E-A41) | TestCollectAcceptanceReturnsPhaseErrorsAfterTheGateWasRecorded | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T63 | R20,R21 (E-A42) | TestCollectAcceptanceCancelledBeforeTheDecisionSavesNothing | internal/services/acceptance_service_test.go | red: compile (undefined: AcceptanceService, SelectAcceptanceSamples, models.AcceptanceSample) |
| T64 | R27,R29 (E-A43) | TestAcceptCommandRefusesBadArgumentsAndAnswerPaths | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |
| T65 | R28 (E-A46) | TestAcceptCommandPrintsNoResultLinesForOtherErrors | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |
| T66 | §4.6 (E-A47) | TestAcceptCommandPrintsZeroCounts | internal/cli/accept_command_test.go | red: compile (undefined: models.AcceptanceResult, newAcceptCommand) |

## Edge cases (step 2 decisions)

Covered by an existing or extended row:
- E-A02 long/unicode run id: T15 (extended). E-A01 whitespace-only `--run`: T16 (extended; decision: trimmed-blank falls back to the report).
- E-A13: T06 (3 entries, 0 strata). E-A26: T21. E-A30 blank zone and BST: T20 (extended). E-A31: T25. E-A32: T20/T25 (failed-fire time is `ScheduledAt`; SimulationFailure has no `At`).
- E-A38: T04, T05, T26 (store truncation is tested in storage). E-A39 and E-A40 (passed, blocked simulate phase call StartPhase): T22 (extended).
- E-A44 spaced `--answers` path: T31 (file named `my answers.json`). E-A45 hard-coded `.forge/` text: T33 (intentional, stated in spec §4.6).
New rows: E-A03 T38, E-A04/A05 T39, E-A06/A07 T40, E-A08 T41, E-A09/A10 T42, E-A11 T08 (extended with negative, MaxInt64, MinInt64 seeds), E-A12/A14/A15 T44, E-A16 T45, E-A18/A19 T47, E-A20 T48, E-A21/A22 T49, E-A23 T50, E-A24 T51, E-A25 T52, E-A27 T53, E-A28/A29 T54, E-A34 T57, E-A35 T58, E-A36/A37 T60, E-A41 T62, E-A42 T63, E-A43 T64, E-A46 T65, E-A47 T66.
Out of scope: E-A17 (blank node/connector/operation names: the spec defines no behaviour; S35 always writes them). E-A33 (blank `fire_run_id` on a failure: S35 always writes it; no rule to test). E-A48 (a harness naming rule; all new test names use the `acceptance` / `accept` prefix and were grepped).

## Decisions taken for the tests (implementer must follow)
- A whitespace-only `--run` counts as blank (R01).
- A blank reason, a verdict other than `pass`/`fail` and a decision other than `yes`/`no` from a prompter give `ErrInvalidInput` with field `reason`, `verdict` or `decision` (exit 2), nothing saved.
- `ctx.Err()` is also checked before the decision question (E-A42).
- A status other than `completed` (including empty) gives `ErrAcceptanceRunIncomplete`; its text must not contain `: ;` when `summary.error` is empty.
- Edge candidate `faulted_fire` matches an entry whose `run_id` equals any `fire_run_id` of that fire's `fire_started` events (retries).
- Session number = 1 + highest session of this run with session > 0; other runs and sessions <= 0 are ignored.
- Spec E12 lists tracker positions 0 and 2 for 3 entries, but the R13 formula gives 0 and 1; T07 uses 4 tracker entries (positions 0 and 2 under both readings). The R13 formula is normative.
- The failed-fire sample time is `SimulationFailure.ScheduledAt`.
- A negative seed must still give positions in [0, n) (non-negative modulo).
- Rejected block reason is `user rejected simulation <id>: <failed> of <total> samples failed` with failed counted from verdicts (0 when all pass).
