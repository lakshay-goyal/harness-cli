# S80 Data handling disclosure: test manifest

Written by feature-tdd. Every owned test package fails to compile now because the S80 types and functions do not exist yet (red: compile). No test is green-before.

| row | requirement | test name | file | status now (red: reason) |
|---|---|---|---|---|
| T01 | R18 | TestDataHandlingRepositorySaveThenFindReturnsEqualRecord | internal/repositories/data_handling_repository_test.go | red: compile (undefined: NewDataHandlingRepository, models.DataHandlingRecord) |
| T02 | R18 | TestDataHandlingRepositoryRejectsUnknownFieldsTrailingDataAndOtherVersions (adds E33 empty and null) | internal/repositories/data_handling_repository_test.go | red: compile (undefined: NewDataHandlingRepository, apperrors.ErrDataHandlingFileCorrupt) |
| T03 | R18, R15 | TestDataHandlingRepositoryMissingFileIsNotExistAndDeleteRemovesIt | internal/repositories/data_handling_repository_test.go | red: compile (undefined: NewDataHandlingRepository) |
| T04 | R01, R02 | TestSummarizeSpecFindsEveryNodeThatLeavesTheMachineWithTheRightCategory | internal/services/data_handling_summary_test.go | red: compile (undefined: DataHandlingSummaryService, NewDataHandlingSummaryService) |
| T05 | R01 | TestSummarizeSpecUsesTheSameReasonsAsTheL0DataEgressRule | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T06 | R03 | TestSummarizeSpecListsBoundInputsOrderedByInputName | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T07 | R04, R06 | TestSummarizeSpecCleansHostsAndListsUndeclaredNodes | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T08 | R05 | TestSummarizeSpecShowsADeclaredHostOnANodeNoRuleRequires | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T09 | R06 | TestSummarizeSpecOfALocalSpecStaysLocal | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T10 | R07 | TestSummarizeSpecIsPureAndNeverCopiesPromptText | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T11 | R08 | TestDescribeVariantBuildsARecordWithoutWritingAFile | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T12 | R09 | TestDescribeVariantReturnsTheVariantErrors (adds E22 corrupt record) | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T13 | R17 | TestFindRecordedReturnsTheRecordForTheCurrentSpec | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T14 | R17 | TestFindRecordedRejectsMissingStaleAndCorruptRecords | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T15 | R10, R11 | TestRunDesignDisclosedAddsDataTextToPickOptionsWithoutChangingTheCallersQuestion | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: DisclosingDesignService, NewDisclosingDesignService) |
| T16 | R11 | TestRunDesignDisclosedPassesOtherQuestionsAndANilPrompterThrough | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T17 | R11 | TestRunDesignDisclosedDoesNotAskWhenAnOptionCannotBeDescribed | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T18 | R12 | TestRunDesignDisclosedRecordsTheAnsweredVariantBeforeReturningTheAnswer | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T19 | R12, R14 | TestRunDesignDisclosedRefusesAnAnswerWithUndeclaredNodes | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: apperrors.ErrDataHandlingUndeclared) |
| T20 | R13 | TestRunDesignDisclosedReturnsSummariesInLetterOrderEvenWhenTheInnerCallFails | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T21 | R14, R15 | TestPickVariantWithUndeclaredNodesReturnsDataHandlingUndeclaredAndWritesNothing | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T22 | R15 | TestPickVariantRecordsThenCallsTheInnerPickInThatOrder | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T23 | R15 | TestPickVariantWhenTheInnerPickFailsRestoresThePreviousRecordAndReturnsTheInnerError | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T24 | R15 | TestPickVariantWhenTheRecordCannotBeSavedReturnsSavingErrorAndSkipsThePick | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: apperrors.ErrSavingDataHandling) |
| T25 | R15 | TestPickVariantWithABadLetterIsLeftToTheInnerService (letters z, A, empty, " b", é) | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T26 | R16 | TestDisclosingServiceForwardsProposeAndDiffUnchanged | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T27 | R19 | TestDisclosingServiceLogsOnlyLettersHashesAndCounts (adds error-path and restore-failure logs) | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T28 | R20 | TestShownTextReplacesControlCharacters (also holds T45 cases) | internal/services/data_handling_summary_text_test.go | red: compile (undefined: replaceControlCharacters) |
| T29 | R20 | TestToDataHandlingDTOReplacesControlCharactersAndBuildsTheHeadline | internal/mappers/design_mapper_data_handling_test.go | red: compile (undefined: ToDataHandlingDTO, models.DataHandlingSummary) |
| T30 | R21 | TestToDisclosedDesignResultDTOKeepsTheS38FieldsAndAddsDataHandling | internal/mappers/design_mapper_data_handling_test.go | red: compile (undefined: ToDisclosedDesignResultDTO, models.DisclosedDesignOutcome) |
| T31 | R22, R23 | TestToDisclosedPickResultDTOAndRecordDTOCarryHashAndTime | internal/mappers/design_mapper_data_handling_test.go | red: compile (undefined: ToDisclosedPickResultDTO, ToDataHandlingRecordDTO) |
| T32 | R21 | TestDisclosedDesignCommandPrintsTheDataHandlingBlockAfterTheS38Text | internal/cli/design_command_data_handling_test.go | red: compile (undefined: newDisclosedDesignCommand, models.DisclosedDesignOutcome) |
| T33 | R21 | TestDisclosedDesignCommandJsonAddsDataHandlingAndPrintsPartialResultOnError | internal/cli/design_command_data_handling_test.go | red: compile (undefined: newDisclosedDesignCommand, dtos.DisclosedDesignResultDTO) |
| T34 | R22 | TestDisclosedDesignPickPrintsTheRecordLineAndTheSection | internal/cli/design_command_data_handling_test.go | red: compile (undefined: newDisclosedDesignCommand, dtos.DisclosedPickResultDTO) |
| T35 | R23 | TestDesignDataHandlingCommandPrintsTheRecordedSection | internal/cli/design_command_data_handling_test.go | red: compile (undefined: newDisclosedDesignCommand, dtos.DataHandlingDTO) |
| T36 | R24 | TestS38DesignConstructorsStillBehaveAsBefore | internal/cli/design_command_data_handling_test.go | red: compile (undefined: same package build; the S38 behaviour itself is already green, the package cannot compile yet) |
| T37 | R10, R12, R21 | (not written) TestDesignShowsDataHandlingAndRecordsThePickedVariant | tests/e2e/wave_12_e2e_test.go | deferred: spec section 7 hands this e2e row to wire-wave-12 (S85 owns wave_12_e2e_test.go); no test in this stage |
| T38 | R23, R17 | (not written) TestDesignDataHandlingCommandShowsTheRecordAndDetectsAChangedSpec | tests/e2e/wave_12_e2e_test.go | deferred: handed to wire-wave-12 |
| T39 | R14, R22 | (not written) TestDesignPickRefusesAVariantWhoseLlmNodeDeclaresNoEgress | tests/e2e/wave_12_e2e_test.go | deferred: handed to wire-wave-12 |
| T40 | R01, R04, R05 (E04) | TestSummarizeSpecTreatsWhitespaceUsesAndHostsAsBlank | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T41 | R01, R02 (E05) | TestSummarizeSpecGivesAnLlmNodeWithAnExternalWriteTheModelProviderCategory | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T42 | R10 (E10) | TestRunDesignDisclosedShortTextShowsOneNodeAndMoreThanThreeHosts | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T43 | R10 (E11) | TestRunDesignDisclosedShortTextForUndeclaredNodesNamesThemAndHidesHosts | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T44 | R03, R04 (E12) | TestSummarizeSpecKeepsUnicodeAndVeryLongTextUntruncated | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T45 | R20 (E13) | covered inside TestShownTextReplacesControlCharacters (tab, DEL, C1, OSC cases) | internal/services/data_handling_summary_text_test.go | red: compile (undefined: replaceControlCharacters) |
| T46 | R20 (E14) | TestDataHandlingUndeclaredErrorReplacesControlCharactersInNodeIDs | internal/apperrors/data_handling_disclosure_errors_test.go | red: compile (undefined: NewErrDataHandlingUndeclared) |
| T47 | §4.2 | TestDataHandlingErrorsHaveExitCodesCodesAndMessages | internal/apperrors/data_handling_disclosure_errors_test.go | red: compile (undefined: NewErrDataHandlingUndeclared and five more constructors) |
| T48 | R18 (E15) | TestSaveRecordKeepsTheOriginalNodeIDInTheSavedFile | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T49 | R07 (E18) | TestSummarizeSpecOfANilSpecStaysLocalWithoutPanicking | internal/services/data_handling_summary_test.go | red: compile (undefined: same package build) |
| T50 | R09 (E22) | covered inside TestDescribeVariantReturnsTheVariantErrors (variant record corrupt, unreadable) | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T51 | R18 (E25) | TestDataHandlingRepositoryFailedSaveWritesOnceAndKeepsTheOldFile | internal/repositories/data_handling_repository_test.go | red: compile (undefined: NewDataHandlingRepository) |
| T52 | R19 (E27) | covered inside TestDisclosingServiceLogsOnlyLettersHashesAndCounts (restore failure warning) | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T53 | R15 (E29) | TestPickVariantWithACorruptPreviousRecordDeletesItWhenTheInnerPickFails | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T54 | R15 (E31) | TestPickVariantTwiceOverwritesTheRecordAndAFailedRepeatRestoresTheFirst | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T55 | R18 (E34) | TestDataHandlingRepositoryReadFailureIsNotReportedAsCorrupt | internal/repositories/data_handling_repository_test.go | red: compile (undefined: NewDataHandlingRepository) |
| T56 | R17 (E36) | TestFindRecordedReportsAMissingRecordBeforeAMalformedSpec | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T57 | R17 (E38) | TestFindRecordedTreatsABlankOrNonHexHashAsStale | internal/services/data_handling_summary_service_test.go | red: compile (undefined: same package build) |
| T58 | R08, R23 (E39) | TestDescribeVariantUsesTheInjectedClockInstant and TestToDataHandlingRecordDTOPrintsTheTimeInUTC | internal/services/data_handling_summary_service_test.go; internal/mappers/design_mapper_data_handling_test.go | red: compile (undefined: same package build) |
| T59 | R12 (E41) | TestRunDesignDisclosedWritesNoRecordForAnAnswerThatIsNotALetter | internal/services/data_handling_summary_design_service_test.go | red: compile (undefined: same package build) |
| T60 | R22 (E43) | TestDisclosedDesignCommandsRejectBadArgumentsBeforeTheService | internal/cli/design_command_data_handling_test.go | red: compile (undefined: newDisclosedDesignCommand) |

## Edge-case decisions (feature-tdd step 2)

| edge case | decision |
|---|---|
| E01 | covered: spec E01, T09 |
| E02 | covered: spec E02, T06 (the text `none bound` is checked in T32 and T29 fields) |
| E03 | covered: spec E03, E09, T07, T21 |
| E04 | new row T40 (whitespace uses and hosts) |
| E05 | new row T41 (llm plus external write) |
| E06 | covered: spec E04, E05, T04; the category texts are in T29 |
| E07 | covered: spec E06, T08 |
| E08 | covered: spec E07, T07 |
| E09 | covered: spec E22, T06 |
| E10 | new row T42 (1 node, more than 3 hosts) |
| E11 | new row T43 (mixed declared and undeclared) |
| E12 | new row T44 (unicode and long text kept whole) |
| E13 | new row T45, as extra cases of T28 (tab, DEL, C1, OSC) |
| E14 | new row T46 (apperrors constructor); T47 adds the exit codes, codes and messages of §4.2 |
| E15 | covered: spec E15, T29, T28; the saved JSON keeps the original id: new row T48 |
| E16 | out of scope for tests: it is a build risk, not behaviour. `replaceControlCharacters` exists unexported in `repositories`, so the `services` and `mappers` packages need their own copies; the executor must grep each package first. The tests call `replaceControlCharacters(string) string` in `services` (T28) and go through the mapper in T29. |
| E17 | covered: spec R07, T10, T27 |
| E18 | new row T49 (nil spec is treated as no nodes) |
| E19 | covered: T10 (no reorder, no change), T06 (map order) |
| E20 | covered: spec R09, E12, T12 |
| E21 | covered: spec E11, T12 |
| E22 | new row T50, inside T12 (corrupt and unreadable variant record) |
| E23 | covered: spec E10, T25 (table extended with `A`, empty, ` b`, `é`) |
| E24 | covered: spec E14, T24 |
| E25 | new rows T51 (one write, old file kept on failure) and T55 |
| E26 | covered: spec E08, E23, T23, T20 |
| E27 | covered: spec E08, T23; the warning leaks no ids: new row T52, inside T27 |
| E28 | out of scope: byte-for-byte restore holds for files the repository wrote (T23 compares bytes of such a file). A hand-edited previous record is re-encoded; the spec's two statements disagree, recorded as decision D??-1. |
| E29 | new row T53 |
| E30 | covered: spec E24, T23 |
| E31 | new row T54 |
| E32 | covered: spec E23, R15, T23 |
| E33 | covered by T02, extended with schema_version 0, empty file and `null` |
| E34 | new row T55 (the repository returns a plain read error, the service wraps it: T14, T23) |
| E35 | covered: spec E19, E25, T14 |
| E36 | new row T56 (missing record wins: exit 3) |
| E37 | covered: spec E20, T14, T38 |
| E38 | new row T57 |
| E39 | new row T58 (service and mapper) |
| E40 | covered: spec E16, E17, E21, T15 (options not aliased), T16 |
| E41 | new row T59 (no record and no panic for empty, unknown and upper-case answers; a multi-select answer is not tested because the spec does not say what to do with it) |
| E42 | covered: spec E16, T33 |
| E43 | new row T60 (argument counts exit 2; an unknown flag only has to fail, as in the S38 tests) |
| E44 | out of scope here: the displayed path is the fixed constant `.forge/data_handling.json` (asserted in T34, T30); a spaced FORGE_DIR belongs to the e2e rows handed to wire-wave-12 |
| E45 | covered: spec R24, T36 |
| E46 | covered: spec R19, T27 (extended to the error paths) |

## Notes

- T24 uses a store that fails only data_handling.json writes, not `testutil.FailingFileStore`: that store also fails reads, so step 4 of R15 would fail first with `ErrLoadingDataHandling` and the saving path would never run.
- T37 to T39 are not written here, as spec section 7 says (level e2e, handed to wire-wave-12).
- The CLI fake embeds S38's `designCommandFakeService` from `design_command_test.go`.
- New package-level test names all start with `dataHandling`, `newDataHandling`, `mustLoadFixedZone` or the test names above.
