# S38 test manifest

Every written row is red because the packages `internal/repositories`, `internal/services`, `internal/mappers` and
`internal/cli` do not compile. The S38 types are undefined: `models.VariantRecord`, `models.VariantLint`,
`models.VariantProposal`, `models.DesignVariant`, `models.DesignOutcome`, `models.VariantDiff`, the `models.VariantLetter*` and
`models.VariantStyle*` constants, `repositories.VariantRepository`, `NewVariantRepository`, `DesignService`,
`DesignServiceDependencies`, `NewDesignService`, `assets.VariantProposalSchemaJSON`, the `apperrors.Err*` design errors,
the `dtos.*DTO` design types, the `mappers.To*DTO` design mappers, `newDesignCommand` and `newDiffCommand`.
Before this commit, every test was type-checked against throwaway stubs of the §4 API in a scratch copy, outside the repo:
`go vet` was clean, so the only red reason is the missing production code.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R23 | TestVariantRepositorySaveThenFindReturnsEqualFiles | internal/repositories/variant_repository_test.go | red: compile (undefined: models.VariantRecord, NewVariantRepository) |
| T02 | R23 | TestVariantRepositoryRejectsUnknownFieldsTrailingDataAndOtherVersions | internal/repositories/variant_repository_test.go | red: compile (undefined: apperrors.ErrVariantFileCorrupt) |
| T03 | R23 | TestVariantRepositoryMissingFileIsNotExist | internal/repositories/variant_repository_test.go | red: compile (undefined: VariantRepository) |
| T04 | R05, R23 | TestVariantRepositoryDeleteVariantRemovesEveryFileAndIgnoresMissingOnes | internal/repositories/variant_repository_test.go | red: compile (undefined: NewVariantRepository) |
| T05 | R01 | TestProposeVariantsRejectsCountsOtherThanTwoOrThree | internal/services/design_service_test.go | red: compile (undefined: DesignService, NewDesignService) |
| T06 | R02 | TestProposeVariantsReturnsThePhaseErrorAndTouchesNothing | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T07 | R03, R25 | TestProposeVariantsTreatsMissingReferenceAndGapsAsNoneRecorded | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T08 | R03, R17 | TestProposeVariantsPassesTypedLoadErrorsThroughAndBlocksThePhase | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T09 | R04 | TestProposeVariantsReturnsProfileErrorsUnchanged | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T10 | R05 | TestProposeVariantsFailsWithDesignInternalWhenTheRandomSourceFails | internal/services/design_service_test.go | red: compile (undefined: apperrors.ErrDesignInternal) |
| T11 | R05 | TestProposeVariantsDeletesFilesOfEveryOldVariant | internal/services/design_service_test.go | red: compile (undefined: repositories.NewVariantRepository) |
| T12 | R06 | TestProposeVariantsStopsWhenTheBaseRunDoesNotComplete | internal/services/design_service_test.go | red: compile (undefined: apperrors.ErrDesignAgentStopped) |
| T13 | R06, R07, R08 | TestProposeVariantsForksTheBaseSessionOncePerVariantInLetterOrder | internal/services/design_service_test.go | red: compile (undefined: assets.VariantProposalSchemaJSON) |
| T14 | R07 | TestProposeVariantsReturnsForkErrorsUnchanged | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T15 | R09 | TestCheckProposalReportsEveryProblemInOrder (+ TestCheckProposalReportsDecodeProblems) | internal/services/design_service_proposal_test.go | red: compile (undefined: models.VariantProposal) |
| T16 | R10 | TestProposeVariantsRepairsABadProposalOnceInTheSameSession | internal/services/design_service_proposal_test.go | red: compile (undefined: models.VariantProposal) |
| T17 | R10 | TestProposeVariantsFailsWhenTheRepairIsAlsoBad | internal/services/design_service_proposal_test.go | red: compile (undefined: apperrors.ErrVariantProposalInvalid) |
| T18 | R08 | TestProposeVariantsReturnsCoreErrorsWithoutRepair | internal/services/design_service_proposal_test.go | red: compile (undefined: NewDesignService) |
| T19 | R11, R15, R16 | TestProposeVariantsSavesEveryFileOfEachVariant | internal/services/design_service_test.go | red: compile (undefined: models.CurrentVariantRecordSchemaVersion) |
| T20 | R15 | TestProposeVariantsWritesVariantRecordLast | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T21 | R12 | TestProposeVariantsKeepsAFailedLintReportAndContinues | internal/services/design_service_test.go | red: compile (undefined: models.VariantLetterB) |
| T22 | R12, R13 | TestProposeVariantsReturnsOtherLintAndReviewErrorsUnchanged | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T23 | R14 | TestProposeVariantsRecordsUnknownCostAndScoresWithNil | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T24 | R17 | TestProposeVariantsMapsSaveFailuresToSavingVariant | internal/services/design_service_test.go | red: compile (undefined: apperrors.ErrSavingVariant) |
| T25 | R17 | TestProposeVariantsReturnsTheOriginalErrorWhenBlockPhaseFails | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T26 | R25 | TestDesignPromptsQuoteEveryInputAsDataAndListTheLintRules | internal/services/design_service_prompts_test.go | red: compile (undefined: models.VariantStyleConservative) |
| T27 | R26 | TestProposeVariantsNeverLogsPromptOrProposalText | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T28 | R18 | TestRunDesignAsksOnceWithPickableOptionsAndPicksTheAnswer | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T29 | R18 | TestRunDesignRecommendsTheEarlierLetterOnATie | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T30 | R18 | TestRunDesignWithoutPrompterOnlyProposes | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T31 | R19 | TestRunDesignWithNoPickableVariantReturnsNoPickableVariant | internal/services/design_service_pick_test.go | red: compile (undefined: apperrors.ErrNoPickableVariant) |
| T32 | R19 | TestRunDesignReturnsPrompterErrorsAndKeepsVariants | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T33 | R20 | TestPickVariantGuardsInOrder | internal/services/design_service_pick_test.go | red: compile (undefined: apperrors.ErrVariantNotPickable, ErrVariantNotFound, ErrVariantChanged) |
| T34 | R21 | TestPickVariantRecordsTheGateSavesTheSpecAndCompletesThePhase | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T35 | R21 | TestPickVariantReturnsPhaseErrorsAndWritesNothing | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T36 | R21 | TestPickVariantSaveFailureLeavesThePhaseRunningAndCanBeRepeated | internal/services/design_service_pick_test.go | red: compile (undefined: apperrors.ErrSavingVariant) |
| T37 | R22 | TestDiffVariantsListsNodeAndEdgeDifferences | internal/services/design_service_diff_test.go | red: compile (undefined: models.NodeFieldChange) |
| T38 | R22 | TestDiffVariantsRejectsSameOrMissingLetters | internal/services/design_service_diff_test.go | red: compile (undefined: NewDesignService) |
| T39 | R24 | TestDesignMapperFormatsCostApprovalsLintAndReview (+ TestDesignMapperCopiesTheVariantSummaryFields, TestDesignMapperBuildsResultPickAndDiffDTOs) | internal/mappers/design_mapper_test.go | red: compile (undefined: models.DesignVariant, dtos.VariantSummaryDTO, ToVariantSummaryDTO) |
| T40 | R24 | TestDesignCommandPrintsTheVariantTableAndThePick | internal/cli/design_command_test.go | red: compile (undefined: models.DesignOutcome, newDesignCommand) |
| T41 | R24 | TestDesignCommandChoosesThePrompterFromFlags | internal/cli/design_command_test.go | red: compile (undefined: newDesignCommand) |
| T42 | R24 | TestDesignCommandWithJsonWritesQuestionsToStderr | internal/cli/design_command_test.go | red: compile (undefined: dtos.DesignResultDTO) |
| T43 | R19, R24 | TestDesignCommandPrintsThePartialOutcomeBeforeTheError | internal/cli/design_command_test.go | red: compile (undefined: apperrors.ErrNoPickableVariant) |
| T44 | R20, R24 | TestDesignPickCommandPrintsThePickLineAndReturnsGuardErrors | internal/cli/design_command_test.go | red: compile (undefined: dtos.PickResultDTO) |
| T45 | R22, R24 | TestDiffCommandPrintsTheSideBySideComparison | internal/cli/diff_command_test.go | red: compile (undefined: newDiffCommand, dtos.VariantDiffDTO) |
| T46 | R08 | TestVariantProposalSchemaIsDraft07AndMatchesTheModel | internal/services/design_service_proposal_test.go | red: compile (undefined: assets.VariantProposalSchemaJSON) |
| T47 | R07, R16 | TestDesignProposesThreeVariantsAndPicksB (e2e) | tests/e2e/wave_05_e2e_test.go | not written here: handed to wire-wave-5 (S45), spec §7 and §8 |
| T48 | R22 | TestDiffComparesTwoSavedVariants (e2e) | tests/e2e/wave_05_e2e_test.go | not written here: handed to wire-wave-5 (S45) |
| T49 | R20 | TestDesignPickRefusesAVariantThatFailedLint (e2e) | tests/e2e/wave_05_e2e_test.go | not written here: handed to wire-wave-5 (S45) |
| T50 | R25 (E-08) | TestDesignContextPromptKeepsAnEmptyClaimListAndUnicodeText | internal/services/design_service_prompts_test.go | red: compile (undefined: NewDesignService) |
| T51 | R03 (E-06, E-07) | TestProposeVariantsReportsCorruptOrUnreadableResearchFiles | internal/services/design_service_test.go | red: compile (undefined: apperrors.ErrLoadingDesignInput) |
| T52 | R25, D12 (E-09) | TestRepairPromptQuotesProblemsAsJSONData | internal/services/design_service_prompts_test.go | red: compile (undefined: models.VariantLetterB) |
| T53 | R05, §4.3 (E-13) | TestProposeVariantsUsesUTCForTheRunIdentifierAndCreatedAt | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T54 | R05, R16 (E-14) | TestProposeVariantsTwiceReplacesTheVariantsAndAuditsBothRuns | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T55 | R05, §4.8 (E-16) | TestProposeVariantsMapsADeleteFailureToSavingVariant | internal/services/design_service_test.go | red: compile (undefined: apperrors.ErrSavingVariant) |
| T56 | R07 (E-18) | TestProposeVariantsStopsWhenAForkReturnsABlankSession | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T57 | §4.5 (E-21) | TestProposeVariantsAcceptsTextAtTheRuneLimits | internal/services/design_service_proposal_test.go | red: compile (undefined: models.VariantProposal) |
| T58 | R14 (E-35) | TestProposeVariantsReturnsOtherCostErrorsUnchanged | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T59 | R23, §4.8 (E-36) | TestProposeVariantsMapsAWriteFailureOfEveryVariantFile | internal/services/design_service_test.go | red: compile (undefined: apperrors.ErrSavingVariant) |
| T60 | §4.9 (E-01, E-59, E-60) | TestDesignAndDiffCommandsRejectBadArgumentsBeforeTheService | internal/cli/design_command_test.go | red: compile (undefined: newDesignCommand, newDiffCommand) |
| T61 | R15, D16 (E-15) | TestPickAndDiffTreatAHalfWrittenVariantAsNotFound | internal/services/design_service_pick_test.go | red: compile (undefined: apperrors.ErrVariantNotFound) |
| T62 | R12 (E-33) | TestProposeVariantsKeepsAFailedLintWithAnEmptyReport | internal/services/design_service_test.go | red: compile (undefined: NewDesignService) |
| T63 | R20, §4.8 (E-41) | TestPickVariantReportsAMissingOrCorruptVariantSpec | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T64 | R21 (E-43) | TestPickVariantTwiceReturnsPhaseNotRunning | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T65 | R21 (E-45) | TestPickVariantReturnsCompletePhaseErrorsAfterSavingTheSpec | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T66 | D13 (E-46) | TestPickVariantAfterAFailedSaveCanPickAnotherVariant | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T67 | R18, R20 (E-54) | TestRunDesignReturnsThePickErrorForAnAnswerOutsideTheOptions | internal/services/design_service_pick_test.go | red: compile (undefined: NewDesignService) |
| T68 | §4.9, S19 (E-56) | TestDesignCommandReturnsAnswerFileErrorsUnchanged | internal/cli/design_command_test.go | red: compile (undefined: newDesignCommand) |

Shared fakes: `internal/services/design_service_fakes_test.go` (the design core, phase, profile, lint, review, cost and scoring
fakes, the prompter, the failing random source, the failing store and the test harness). Every package-level test name starts
with `design`, `variantRepository`, `designCommand`, `designMapper` or `diffCommand`, so it cannot clash with the parallel wave-5 specs.

## Edge-case decisions (step 2)

| edge case | decision |
|---|---|
| E-01 | Covered by T05 (0, 1, 4, -1 for ProposeVariants and RunDesign) and new row T60 (`--variants abc` fails with no service call). |
| E-02 | Covered by T06. |
| E-03 | Covered by T11 and T54 (old variants are deleted at every start). Running, passed and blocked restarts belong to S03 R07/R10 and its tests. |
| E-04 | Covered by T33 (no files: exit 3 before any phase call) and T35 (phase passed: exit 5). |
| E-05 | Covered by T08. |
| E-06 | New row T51 (corrupt reference.json or gaps.json: the S06 typed error unchanged). |
| E-07 | New row T51 (unreadable reference, gaps or claims: `ErrLoadingDesignInput` naming the file). |
| E-08 | New row T50. |
| E-09 | Covered by T26 for input files. New row T52 for the repair-problems block. |
| E-10 | Out of scope: the spec sets no prompt size cap. Recorded as a known limit (decision). |
| E-11 | Covered by T09 (invalid override and missing system prompt). |
| E-12 | Covered by T10 (read error and short read). |
| E-13 | New row T53 (clock in a +05:30 zone). |
| E-14 | New row T54. |
| E-15 | New row T61. |
| E-16 | New row T55. |
| E-17 | Covered by T12. |
| E-18 | New row T56 (decision: a blank fork session is `ErrDesignAgentStopped`, exit 9). |
| E-19 | Covered by T15. |
| E-20 | Covered by T15 (TestCheckProposalReportsDecodeProblems: not JSON, JSON array). |
| E-21 | Covered by T15 (81 multi-byte runes rejected) and new row T57 (exactly 80, 600 and 200 runes, multi-byte and padded, accepted). |
| E-22 | Covered by T15 (tab in title, newline in summary, bell in a trade-off: all rejected; decision). |
| E-23 | Covered by T15 (zero trade-offs, six trade-offs, blank `tradeoffs[1]`). |
| E-24 | Covered by T15 (stop reason with a valid proposal and with no output). |
| E-25 | Covered by T15 (wrong letter, wrong style, schema_version 2, spec missing). |
| E-26 | Covered by T15 (CheckSpec problem `nodes[1].effects`). |
| E-27 | Covered by T16 (resume of the first attempt's session, cost of both forked runs only). |
| E-28 | Covered by T17 (exact message with and without ` (and N more)`). |
| E-29 | Covered by T18. |
| E-30 | Covered by T25. |
| E-31 | Covered by T17 (a stays saved, no audit entry, phase blocked). |
| E-32 | Covered by T21 (wrapped `ErrLintFailed`). |
| E-33 | New row T62. |
| E-34 | Covered by T20 and T22. |
| E-35 | Covered by T23 and new row T58 (any other cost error unchanged, code `internal`). |
| E-36 | New row T59 (each of the five files). |
| E-37 | Covered by T25. |
| E-38 | Covered by T33 (`d`, `B`, `""`, `a `, `ab`). |
| E-39 | Covered by T02 (empty file included). |
| E-40 | Covered by T33 (two-file deletions name the first file in record, lint, review, score order). |
| E-41 | New row T63 (decision: missing gives exit 3 naming `variants/<x>/spec.yaml`, corrupt gives S05's error, exit 2). |
| E-42 | Covered by T33. |
| E-43 | New row T64. |
| E-44 | Covered by T36 (a second gate entry is expected: D13 says picking again repairs it). |
| E-45 | New row T65. |
| E-46 | New row T66. |
| E-47 | Covered by T38 and T45. |
| E-48 | Covered by T38. |
| E-49 | Covered by T37. |
| E-50 | Not applicable: a changed spec fails the hash check (R20/R22), so a saved variant never has duplicate ids. Nodes are marshalled from Go structs, so key order and number format are fixed. |
| E-51 | Not applicable: node ids match `^[a-z][a-z0-9_]*$`. |
| E-52 | Covered by T31. |
| E-53 | Covered by T29. |
| E-54 | New row T67. |
| E-55 | Covered by T41. |
| E-56 | New row T68. |
| E-57 | Covered by T42 and T43 (JSON partial outcome). |
| E-58 | Covered by T32. |
| E-59 | New row T60. |
| E-60 | New row T60. |
| E-61 | Covered by T13 (working directory `/work/demo project` passed unchanged). |
| E-62 | Covered by T27. |
| E-63 | Out of scope: the §4.9 table does not print the title, and the style column holds only three fixed ASCII words. |
| E-64 | Covered by T39 for cost 0 and a large cost. NaN and Inf are out of scope: S22 and S33 produce finite values (decision). |
| E-65 | Out of scope: concurrent `forge design` runs are a known limit (D06, atomic writes per file only). Recorded as a decision. |
